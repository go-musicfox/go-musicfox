package util

import (
	"fmt"

	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/symbol"
)

const SubmitText = "Submit"

func GetFocusedPrompt() string {
	return style.CurrentStyleSet().Prompt.Render(GetBlurredPrompt())
}

func GetBlurredPrompt() string {
	prompt := symbol.Get(symbol.InputPrompt)
	if prompt == "" {
		return ""
	}
	return prompt + " "
}

func GetFocusedButton(text string) string {
	return fmt.Sprintf("[ %s ]", style.CurrentStyleSet().Button.Render(text))
}

func GetBlurredButton(text string) string {
	return fmt.Sprintf("[ %s ]", style.CurrentStyleSet().ButtonBlurred.Render(text))
}

func GetFocusedSubmitButton() string {
	return GetFocusedButton(SubmitText)
}

func GetBlurredSubmitButton() string {
	return GetBlurredButton(SubmitText)
}
