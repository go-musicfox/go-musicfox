// Package playlist manages playback queues, play modes and snapshot state.
package playlist

import (
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

// playlistManager PlaylistManager接口的具体实现
type playlistManager struct {
	mu           sync.RWMutex            // 读写锁，保证线程安全
	currentIndex int                     // 当前播放歌曲的索引
	playlist     []structs.Song          // 播放列表
	playMode     PlayMode                // 当前播放模式策略
	playModes    map[types.Mode]PlayMode // 所有可用的播放模式
}

// NewPlaylistManager 创建一个新的播放列表管理器
func NewPlaylistManager() PlaylistManager {
	manager := &playlistManager{
		currentIndex: -1,
		playlist:     make([]structs.Song, 0),
		playModes:    make(map[types.Mode]PlayMode),
	}

	// 注册所有播放模式
	manager.registerPlayModes()

	// 设置默认播放模式为顺序播放（因为目前只实现了这个模式）
	manager.playMode = manager.playModes[types.PmOrdered]

	return manager
}

// registerPlayModes 注册所有播放模式
func (pm *playlistManager) registerPlayModes() {
	// 列表循环
	pm.playModes[types.PmListLoop] = NewListLoopPlayMode()

	// 顺序播放
	pm.playModes[types.PmOrdered] = NewOrderedPlayMode()

	// 单曲循环
	pm.playModes[types.PmSingleLoop] = NewSingleLoopPlayMode()

	// 列表随机
	pm.playModes[types.PmListRandom] = NewListRandomPlayMode()

	// 无限随机
	pm.playModes[types.PmInfRandom] = NewInfiniteRandomPlayMode()

	// 心动模式
	pm.playModes[types.PmIntelligent] = NewIntelligentPlayMode()
}

// SupportedPlayModes 获取支持的播放模式
func (pm *playlistManager) SupportedPlayModes() []types.Mode {
	return slices.Collect(maps.Keys(pm.playModes))
}

// Initialize 初始化播放列表和当前播放索引
func (pm *playlistManager) Initialize(index int, playlist []structs.Song) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if len(playlist) == 0 {
		pm.playlist = make([]structs.Song, 0)
		pm.currentIndex = -1
		// 保存状态
		go pm.saveStateAsync()
		return nil
	}

	if index < 0 || index >= len(playlist) {
		return newPlaylistError("initialize", ErrInvalidIndex)
	}

	pm.playlist = make([]structs.Song, len(playlist))
	copy(pm.playlist, playlist)
	pm.currentIndex = index

	// 通知当前播放模式播放列表已变化
	if pm.playMode != nil {
		if err := pm.playMode.Initialize(pm.currentIndex, pm.playlist); err != nil {
			return newPlaylistError("initialize", err)
		}
	}

	// 保存状态
	go pm.saveStateAsync()

	return nil
}

// GetPlaylist 获取当前播放列表
func (pm *playlistManager) GetPlaylist() []structs.Song {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make([]structs.Song, len(pm.playlist))
	copy(result, pm.playlist)
	return result
}

// GetCurrentIndex 获取当前播放歌曲的索引
func (pm *playlistManager) GetCurrentIndex() int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	return pm.currentIndex
}

// GetCurrentSong 获取当前播放的歌曲
func (pm *playlistManager) GetCurrentSong() (structs.Song, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if len(pm.playlist) == 0 {
		return structs.Song{}, newPlaylistError("get current song", ErrEmptyPlaylist)
	}

	if pm.currentIndex < 0 || pm.currentIndex >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("get current song", ErrNoCurrentSong)
	}

	return pm.playlist[pm.currentIndex], nil
}

// PeekNextSong 返回自动切歌的下一首歌曲，不改变当前索引和播放模式状态。
// 只对无副作用的确定性模式生效；随机/智能模式的 NextSong 会推进内部序列，
// 因此直接返回 ErrNoNextSong。
func (pm *playlistManager) PeekNextSong() (structs.Song, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if len(pm.playlist) == 0 {
		return structs.Song{}, newPlaylistError("peek next song", ErrEmptyPlaylist)
	}
	if pm.playMode == nil {
		return structs.Song{}, newPlaylistError("peek next song", ErrInvalidPlayMode)
	}
	switch pm.playMode.GetMode() {
	case types.PmOrdered, types.PmListLoop, types.PmSingleLoop:
	default:
		return structs.Song{}, newPlaylistError("peek next song", ErrNoNextSong)
	}
	if pm.currentIndex < 0 || pm.currentIndex >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("peek next song", ErrNoCurrentSong)
	}

	nextIndex, err := pm.playMode.NextSong(pm.currentIndex, pm.playlist, false)
	if err != nil {
		return structs.Song{}, newPlaylistError("peek next song", err)
	}
	if nextIndex < 0 || nextIndex >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("peek next song", ErrNoNextSong)
	}
	return pm.playlist[nextIndex], nil
}

// NextSong 切换到下一首歌曲
func (pm *playlistManager) NextSong(manual bool) (structs.Song, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if len(pm.playlist) == 0 {
		return structs.Song{}, newPlaylistError("next song", ErrEmptyPlaylist)
	}

	if pm.playMode == nil {
		return structs.Song{}, newPlaylistError("next song", ErrInvalidPlayMode)
	}

	nextIndex, err := pm.playMode.NextSong(pm.currentIndex, pm.playlist, manual)
	if err != nil {
		return structs.Song{}, newPlaylistError("next song", err)
	}

	if nextIndex < 0 || nextIndex >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("next song", ErrNoNextSong)
	}

	pm.currentIndex = nextIndex
	return pm.playlist[pm.currentIndex], nil
}

// PreviousSong 切换到上一首歌曲
func (pm *playlistManager) PreviousSong(manual bool) (structs.Song, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if len(pm.playlist) == 0 {
		return structs.Song{}, newPlaylistError("previous song", ErrEmptyPlaylist)
	}

	if pm.playMode == nil {
		return structs.Song{}, newPlaylistError("previous song", ErrInvalidPlayMode)
	}

	prevIndex, err := pm.playMode.PreviousSong(pm.currentIndex, pm.playlist, manual)
	if err != nil {
		return structs.Song{}, newPlaylistError("previous song", err)
	}

	if prevIndex < 0 || prevIndex >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("previous song", ErrNoPreviousSong)
	}

	pm.currentIndex = prevIndex
	return pm.playlist[pm.currentIndex], nil
}

// RemoveSong 从播放列表中移除指定索引的歌曲
func (pm *playlistManager) RemoveSong(index int) (structs.Song, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if len(pm.playlist) == 0 {
		return structs.Song{}, newPlaylistError("remove song", ErrEmptyPlaylist)
	}

	if index < 0 || index >= len(pm.playlist) {
		return structs.Song{}, newPlaylistError("remove song", ErrIndexOutOfRange)
	}

	// 移除歌曲
	pm.playlist = append(pm.playlist[:index], pm.playlist[index+1:]...)

	// 处理当前播放索引的调整
	var nextSong structs.Song
	var err error

	if len(pm.playlist) == 0 {
		// 播放列表为空
		pm.currentIndex = -1
		// 保存状态
		go pm.saveStateAsync()
		return structs.Song{}, newPlaylistError("remove song", ErrEmptyPlaylist)
	}

	if index == pm.currentIndex {
		// 删除的是当前播放的歌曲
		if pm.currentIndex >= len(pm.playlist) {
			// 当前索引超出范围，调整到最后一首
			pm.currentIndex = len(pm.playlist) - 1
		}
		nextSong = pm.playlist[pm.currentIndex]
	} else if index < pm.currentIndex {
		// 删除的歌曲在当前播放歌曲之前，需要调整索引
		pm.currentIndex--
		nextSong = pm.playlist[pm.currentIndex]
	} else {
		// 删除的歌曲在当前播放歌曲之后，不需要调整索引
		nextSong = pm.playlist[pm.currentIndex]
	}

	// 通知播放模式播放列表已变化
	if pm.playMode != nil {
		if err := pm.playMode.OnPlaylistChanged(pm.currentIndex, pm.playlist); err != nil {
			return nextSong, newPlaylistError("remove song", err)
		}
	}

	// 保存状态
	go pm.saveStateAsync()

	return nextSong, err
}

// SetPlayMode 设置播放模式
func (pm *playlistManager) SetPlayMode(mode types.Mode) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	playMode, exists := pm.playModes[mode]
	if !exists {
		return newPlaylistError("set play mode", ErrInvalidPlayMode)
	}

	pm.playMode = playMode

	// 初始化新的播放模式
	if len(pm.playlist) > 0 && pm.currentIndex >= 0 {
		if err := pm.playMode.Initialize(pm.currentIndex, pm.playlist); err != nil {
			return newPlaylistError("set play mode", err)
		}

		// 保存状态
		go pm.saveStateAsync()
	}
	return nil
}

// GetPlayMode 获取当前播放模式
func (pm *playlistManager) GetPlayMode() types.Mode {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if pm.playMode == nil {
		return types.PmUnknown
	}

	return pm.playMode.GetMode()
}

// GetPlayModeName 获取当前播放模式的名称
func (pm *playlistManager) GetPlayModeName() string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	if pm.playMode == nil {
		return "Unknown"
	}

	return pm.playMode.GetModeName()
}

// SaveState 保存播放列表状态到存储
func (pm *playlistManager) SaveState() error {
	if storage.DBManager == nil {
		// 存储未初始化（如测试环境）时跳过保存
		return nil
	}

	pm.mu.RLock()
	defer pm.mu.RUnlock()

	// 创建播放列表快照
	snapshot := storage.NewPlayerSnapshot(pm.currentIndex, pm.playlist, time.Now())

	// 保存到存储
	table := storage.NewTable()
	return table.SetByKVModel(snapshot, snapshot)
}

// LoadState 从存储加载播放列表状态
func (pm *playlistManager) LoadState() error {
	if storage.DBManager == nil {
		// 存储未初始化（如测试环境）时跳过加载
		return nil
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()

	// 添加panic恢复，防止在测试环境中出现问题
	defer func() {
		if r := recover(); r != nil {
			// 在测试环境或storage未初始化时忽略错误
			slog.Error("panic when playlistManager.LoadState", slog.Any("err", r))
		}
	}()

	// 从存储加载播放列表快照
	table := storage.NewTable()
	jsonStr, err := table.GetByKVModel(storage.PlayerSnapshot{})
	if err != nil {
		return err
	}

	if len(jsonStr) == 0 {
		return nil // 没有保存的状态
	}

	var snapshot storage.PlayerSnapshot
	if err := json.Unmarshal(jsonStr, &snapshot); err != nil {
		return err
	}

	// 恢复播放列表状态。旧快照可能包含依赖临时直链的条目（直播/音乐电台），
	// 其 URL 不随快照持久化，恢复后无法播放，直接丢弃。
	pm.playlist, pm.currentIndex = restorePlaylist(snapshot.Playlist, snapshot.CurSongIndex)

	// 通知播放模式播放列表已变化
	if pm.playMode != nil {
		_ = pm.playMode.OnPlaylistChanged(pm.currentIndex, pm.playlist)
	}

	return nil
}

// restorePlaylist drops entries that cannot be played after a restart: live
// radio uses synthetic negative ids and DIFM/direct entries rely on URLs that
// are not persisted. RSS episodes also use negative ids but can be resolved
// again from their feed URL and GUID, so they are kept.
func restorePlaylist(playlist []structs.Song, curIndex int) ([]structs.Song, int) {
	restored := make([]structs.Song, 0, len(playlist))
	nextIndex := 0
	for i, song := range playlist {
		if (song.Id <= 0 && song.RSS == nil) || song.DirectURL != "" {
			continue
		}
		if i == curIndex {
			nextIndex = len(restored)
		}
		restored = append(restored, song)
	}
	if len(restored) == 0 {
		nextIndex = 0
	}
	return restored, nextIndex
}

// saveStateAsync 异步保存状态，避免阻塞主线程
func (pm *playlistManager) saveStateAsync() {
	if storage.DBManager == nil {
		// 存储未初始化（如测试环境）时跳过保存
		return
	}

	// 创建播放列表快照
	pm.mu.RLock()
	snapshot := storage.NewPlayerSnapshot(pm.currentIndex, pm.playlist, time.Now())
	pm.mu.RUnlock()

	// 保存到存储，添加错误处理
	defer func() {
		if r := recover(); r != nil {
			// 在测试环境或storage未初始化时忽略错误
			slog.Error("panic when playlistManager.saveStateAsync", slog.Any("err", r))
		}
	}()

	table := storage.NewTable()
	_ = table.SetByKVModel(snapshot, snapshot)
}
