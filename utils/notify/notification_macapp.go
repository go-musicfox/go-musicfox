//go:build macapp

// Package notify delivers desktop and in-app notifications.
package notify

import (
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
)

type NotifyContent struct {
	Title   string
	Text    string
	Url     string
	Icon    string
	GroupId string
	// Level 控制 TUI 内 toast 的语义级别（颜色/图标），默认 ToastInfo。
	// 不影响桌面通知。
	Level ToastLevel
	// ActionLabel 非空时，TUI toast 显示操作按钮：CopyText 非空则复制文本，
	// 否则 Url 非空则打开链接。
	ActionLabel string
	// CopyText 非空时，TUI toast 的 ActionLabel 按钮复制该文本。
	CopyText string
	// SkipInApp 为 true 时只发桌面通知，不弹 TUI 内 toast。
	// 用于与播放栏信息重复、且在窄屏上会遮挡内容的通知（如切歌）。
	SkipInApp bool
}

var notificationDelegate = cocoa.NewUserNotificationDelegate()

func Notify(content NotifyContent) {
	// TUI 内 toast 独立于桌面通知开关，由 UI 层的 InApp 配置控制。
	emitToast(content, content.Level)
	if !configs.AppConfig.Main.Notification.Enable {
		return
	}

	center := cocoa.NSUserNotificationCenter_defaultCenter()
	center.SetDelegate(notificationDelegate.ID())

	notification := cocoa.NewNSUserNotification()

	notification.SetTitle(content.Title)
	notification.SetInformativeText(content.Text)
	notification.SetSoundNameNil()

	if content.Icon != "" {
		localPath, err := downloadIcon(content.Icon)
		if err == nil && localPath != "" {
			notification.SetContentImage(localPath)
		}
	}

	if content.Url != "" {
		userInfo := core.NSMutableDictionary_initWithCapacity(1)
		userInfo.SetValueForKey(core.String("openUrl"), core.NSObject{ID: core.String(content.Url).ID})
		notification.SetUserInfo(userInfo.ID)
	}

	center.DeliverNotification(notification)
}

func downloadIcon(url string) (string, error) {
	url = strings.ReplaceAll(url, "http://", "https://")
	if !strings.Contains(url, "https://") {
		return "", fmt.Errorf("invalid icon URL")
	}

	h := fnvHash(url)
	iconFile := filepath.Join(os.TempDir(), "musicfox", fmt.Sprintf("%s.jpg", h))

	if _, err := os.Stat(iconFile); err == nil {
		return iconFile, nil
	}

	if err := os.MkdirAll(filepath.Dir(iconFile), 0o755); err != nil {
		return "", err
	}

	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	file, err := os.Create(iconFile)
	if err != nil {
		return "", err
	}
	defer file.Close()

	if _, err := io.Copy(file, resp.Body); err != nil {
		return "", err
	}

	return iconFile, nil
}

func fnvHash(s string) string {
	h := fnv.New64a()
	h.Write([]byte(s))
	return fmt.Sprintf("%x", h.Sum64())
}
