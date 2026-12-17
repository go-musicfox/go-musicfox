//go:build darwin

package remote_control

import (
	"sync"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/mediaplayer"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/netease"
	"github.com/go-musicfox/go-musicfox/utils/osx"
)

var stateMap = map[types.State]mediaplayer.MPNowPlayingPlaybackState{
	types.Unknown:     mediaplayer.MPNowPlayingPlaybackStateUnknown,
	types.Buffering:   mediaplayer.MPNowPlayingPlaybackStateUnknown,
	types.Playing:     mediaplayer.MPNowPlayingPlaybackStatePlaying,
	types.Paused:      mediaplayer.MPNowPlayingPlaybackStatePaused,
	types.Stopped:     mediaplayer.MPNowPlayingPlaybackStateStopped,
	types.Interrupted: mediaplayer.MPNowPlayingPlaybackStateInterrupted,
}

type RemoteControl struct {
	nowPlayingCenter    *mediaplayer.MPNowPlayingInfoCenter
	remoteCommandCenter *mediaplayer.MPRemoteCommandCenter
	commandHandler      *remoteCommandHandler
	curArtwork          mediaplayer.MPMediaItemArtwork
	curArtworkUrl       string
	l                   sync.Mutex
}

const (
	MediaTypeNone = iota
	MediaTypeAudio
	MediaTypeVedio
)

func NewRemoteControl(p Controller, _ PlayingInfo) *RemoteControl {
	playingCenter := mediaplayer.MPNowPlayingInfoCenter_defaultCenter()
	commandCenter := mediaplayer.MPRemoteCommandCenter_sharedCommandCenter()
	commandHandler := remoteCommandHandler_new(p)

	ctrl := &RemoteControl{
		nowPlayingCenter:    &playingCenter,
		remoteCommandCenter: &commandCenter,
		commandHandler:      &commandHandler,
	}
	ctrl.registerCommands()
	ctrl.nowPlayingCenter.SetPlaybackState(mediaplayer.MPNowPlayingPlaybackStateStopped)
	return ctrl
}

func (s *RemoteControl) registerCommands() {
	number := core.NSNumber_numberWithDouble(15.0)
	defer number.Release()
	intervals := core.NSArray_arrayWithObject(number.NSObject)
	defer intervals.Release()

	s.remoteCommandCenter.SkipBackwardCommand().SetPreferredIntervals(intervals)
	s.remoteCommandCenter.SkipForwardCommand().SetPreferredIntervals(intervals)

	s.remoteCommandCenter.PlayCommand().AddTargetAction(s.commandHandler.ID, sel_handlePlayCommand)
	s.remoteCommandCenter.PauseCommand().AddTargetAction(s.commandHandler.ID, sel_handlePauseCommand)
	s.remoteCommandCenter.StopCommand().AddTargetAction(s.commandHandler.ID, sel_handleStopCommand)
	s.remoteCommandCenter.TogglePlayPauseCommand().AddTargetAction(s.commandHandler.ID, sel_handleTogglePlayPauseCommand)
	s.remoteCommandCenter.PreviousTrackCommand().AddTargetAction(s.commandHandler.ID, sel_handlePreviousTrackCommand)
	s.remoteCommandCenter.NextTrackCommand().AddTargetAction(s.commandHandler.ID, sel_handleNextTrackCommand)
	s.remoteCommandCenter.ChangeRepeatModeCommand().AddTargetAction(s.commandHandler.ID, sel_handleChangeRepeatModeCommand)
	s.remoteCommandCenter.ChangeShuffleModeCommand().AddTargetAction(s.commandHandler.ID, sel_handleChangeShuffleModeCommand)
	// s.remoteCommandCenter.ChangePlaybackRateCommand().AddTargetAction(s.commandHandler.ID, sel_handleChangePlaybackRateCommand)
	// s.remoteCommandCenter.SeekBackwardCommand().AddTargetAction(s.commandHandler.ID, sel_handleSeekBackwardCommand)
	// s.remoteCommandCenter.SeekForwardCommand().AddTargetAction(s.commandHandler.ID, sel_handleSeekForwardCommand)
	// s.remoteCommandCenter.SkipForwardCommand().AddTargetAction(s.commandHandler.ID, sel_handleSkipForwardCommand)
	// s.remoteCommandCenter.SkipBackwardCommand().AddTargetAction(s.commandHandler.ID, sel_handleSkipBackwardCommand)
	s.remoteCommandCenter.ChangePlaybackPositionCommand().AddTargetAction(s.commandHandler.ID, sel_handleChangePlaybackPositionCommand)

	likeCmd := s.remoteCommandCenter.LikeCommand()
	likeCmd.SetEnabled(true)
	likeCmd.SetLocalizedTitle(core.String("喜欢"))
	likeCmd.SetLocalizedShortTitle(core.String("喜欢"))
	likeCmd.AddTargetAction(s.commandHandler.ID, sel_handleLikeCommand)

	// dislikeCmd := s.remoteCommandCenter.DislikeCommand()
	// dislikeCmd.SetEnabled(true)
	// dislikeCmd.SetLocalizedTitle(core.String("不喜欢"))
	// dislikeCmd.SetLocalizedShortTitle(core.String("不喜欢"))
	// dislikeCmd.AddTargetAction(s.commandHandler.ID, sel_handleDislikeCommand)
	// dislikeCmd.SetActive(false)

	// s.remoteCommandCenter.BookmarkCommand().AddTargetAction(s.commandHandler.ID, sel_handleBookmarkCommand)
	// s.remoteCommandCenter.EnableLanguageOptionCommand().AddTargetAction(s.commandHandler.ID, sel_handleEnableLanguageOptionCommand)
	// s.remoteCommandCenter.DisableLanguageOptionCommand().AddTargetAction(s.commandHandler.ID, sel_handleDisableLanguageOptionCommand)

	workspaceNC := cocoa.NSWorkspace_sharedWorkspace().NotificationCenter()
	workspaceNC.AddObserverSelectorNameObject(s.commandHandler.ID, sel_handleWillSleepOrPowerOff, core.String("NSWorkspaceWillSleepNotification"), core.NSObject{})
	workspaceNC.AddObserverSelectorNameObject(s.commandHandler.ID, sel_handleWillSleepOrPowerOff, core.String("NSWorkspaceWillPowerOffNotification"), core.NSObject{})
	workspaceNC.AddObserverSelectorNameObject(s.commandHandler.ID, sel_handleDidWake, core.String("NSWorkspaceDidWakeNotification"), core.NSObject{})
}

func (s *RemoteControl) SetPlayingInfo(info PlayingInfo) {
	total := info.TotalDuration.Seconds()
	ur := info.PassedDuration.Seconds()

	dic := core.NSMutableDictionary_init()
	defer dic.Release()

	setKV := func(k core.NSString, v core.NSObject) {
		dic.SetValueForKey(k, v)
		k.Release()
		v.Release()
	}

	setKV(core.String(mediaplayer.MPMediaItemPropertyPlaybackDuration), core.NSNumber_numberWithDouble(total).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyPersistentID), core.NSNumber_numberWithInt(int32(info.TrackID)).NSObject)
	if info.TrackID > 0 {
		setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyExternalContentIdentifier), core.String(netease.WebUrlOfSong(info.TrackID)).NSObject)
	}
	setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyServiceIdentifier), core.String(types.GroupID).NSObject)
	if info.QueueCount > 0 && info.QueueIndex >= 0 {
		setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyPlaybackQueueIndex), core.NSNumber_numberWithInt(int32(info.QueueIndex)).NSObject)
		setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyPlaybackQueueCount), core.NSNumber_numberWithInt(int32(info.QueueCount)).NSObject)
	}
	setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyElapsedPlaybackTime), core.NSNumber_numberWithDouble(ur).NSObject)
	// 系统按 ElapsedPlaybackTime + PlaybackRate 自行推算进度；缺该键时进度
	// 不会随时间推进，只在下次 SetNowPlayingInfo 时跳到新快照。
	playbackRate := 0.0
	if info.State == types.Playing {
		playbackRate = 1.0
	}
	setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyPlaybackRate), core.NSNumber_numberWithDouble(playbackRate).NSObject)
	setKV(core.String(mediaplayer.MPNowPlayingInfoPropertyMediaType), core.NSNumber_numberWithInt(MediaTypeAudio).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyMediaType), core.NSNumber_numberWithInt(int32(mediaplayer.MPMediaTypeMusic)).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyTitle), core.String(info.Name).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyAlbumTitle), core.String(info.Album).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyArtist), core.String(info.Artist).NSObject)
	setKV(core.String(mediaplayer.MPMediaItemPropertyAlbumArtist), core.String(info.AlbumArtist).NSObject)

	osVersion := osx.OsVersion()
	if info.PicUrl != "" && osVersion.Major > 10 { // NOTE: 老版本会报错，暂时不设置图片
		picUrl := app.AddResizeParamForPicUrl(info.PicUrl, 200)
		s.l.Lock()
		if s.curArtworkUrl != picUrl {
			lastArtwork := s.curArtwork
			defer lastArtwork.Release()

			s.curArtworkUrl = picUrl
			url := core.NSURL_URLWithString(core.String(picUrl))
			defer url.Release()
			image := cocoa.NSImage_alloc()
			if i := image.InitWithContentsOfURL(url); i.ID > 0 {
				image = i
				s.curArtwork = mediaplayer.MPMediaItemArtwork_alloc().InitWithImage(image)
				defer image.Release()
			}
		}
		s.l.Unlock()
		if s.curArtwork.ID > 0 {
			dic.SetValueForKey(core.String(mediaplayer.MPMediaItemPropertyArtwork), s.curArtwork.NSObject)
		}
	}

	s.nowPlayingCenter.SetPlaybackState(stateMap[info.State])
	s.nowPlayingCenter.SetNowPlayingInfo(dic.NSDictionary)

	// mac 26不生效，重新注册command
	s.registerCommands()

	// 系统 Now Playing / CarPlay 会读取这些命令状态展示播放模式与喜欢状态。
	s.remoteCommandCenter.ChangeRepeatModeCommand().SetCurrentRepeatType(repeatTypeOfLoopStatus(info.LoopStatus))
	s.remoteCommandCenter.ChangeShuffleModeCommand().SetCurrentShuffleType(shuffleTypeOfBool(info.Shuffle))
	s.remoteCommandCenter.LikeCommand().SetActive(info.Liked)
}

func repeatTypeOfLoopStatus(loopStatus string) mediaplayer.MPRepeatType {
	switch loopStatus {
	case "Track":
		return mediaplayer.MPRepeatTypeOne
	case "Playlist":
		return mediaplayer.MPRepeatTypeAll
	default:
		return mediaplayer.MPRepeatTypeOff
	}
}

func shuffleTypeOfBool(shuffle bool) mediaplayer.MPShuffleType {
	if shuffle {
		return mediaplayer.MPShuffleTypeItems
	}
	return mediaplayer.MPShuffleTypeOff
}

func (s *RemoteControl) SetPosition(time.Duration) {
}

func (s *RemoteControl) EmitSeeked(time.Duration) {
}

func (s *RemoteControl) Release() {
	s.nowPlayingCenter.Release()
	s.remoteCommandCenter.Release()
}
