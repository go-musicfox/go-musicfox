package ui

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/utils/notify"
)

func TestToastCopyTextAction(t *testing.T) {
	spec := buildToastNotificationSpec(notify.NotifyContent{
		ActionLabel: "复制链接",
		CopyText:    "https://example.com/invite",
	}, notify.ToastInfo, nil)
	if len(spec.Actions) != 1 {
		t.Fatalf("actions = %d, want 1", len(spec.Actions))
	}
	if spec.Actions[0].ID != toastCopyTextActionID || spec.Actions[0].Label != "复制链接" {
		t.Fatalf("action = %+v", spec.Actions[0])
	}
	if spec.OnAction == nil {
		t.Fatal("copy action callback is nil")
	}
}
