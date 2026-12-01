package version

import (
	"cmp"
	"io"
	"net/http"
	"strings"

	"github.com/buger/jsonparser"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

// CheckUpdate 检查更新
func CheckUpdate() (bool, string) {
	response, err := http.Get(types.AppCheckUpdateUrl)
	if err != nil {
		return false, ""
	}
	defer response.Body.Close()

	jsonBytes, err := io.ReadAll(response.Body)
	if err != nil {
		return false, ""
	}

	tag, err := jsonparser.GetString(jsonBytes, "tag_name")
	if err != nil {
		return false, ""
	}

	// Nightlies are built after their base release; do not offer that release
	// as an update. The update endpoint continues to track stable releases only.
	current := types.AppVersion
	if !strings.HasSuffix(current, "-dev") {
		current, _, _ = strings.Cut(current, "-nightly.")
	}
	return CompareVersion(tag, current, false), tag
}

func CompareVersion(v1, v2 string, equal bool) bool {
	var (
		v1IsDev = strings.HasSuffix(v1, "-dev")
		v2IsDev = strings.HasSuffix(v2, "-dev")
	)
	if v1IsDev && !v2IsDev {
		return true
	}
	if !v1IsDev && v2IsDev {
		return false
	}

	v1, _, _ = strings.Cut(strings.TrimPrefix(v1, "v"), "+")
	v2, _, _ = strings.Cut(strings.TrimPrefix(v2, "v"), "+")
	base1, pre1, _ := strings.Cut(v1, "-")
	base2, pre2, _ := strings.Cut(v2, "-")
	order := compareIdentifiers(base1, base2)
	if order == 0 {
		switch {
		case pre1 == "" && pre2 != "":
			order = 1
		case pre1 != "" && pre2 == "":
			order = -1
		default:
			order = compareIdentifiers(pre1, pre2)
		}
	}
	return order > 0 || equal && order == 0
}

// compareIdentifiers compares dot-separated identifiers without integer limits.
func compareIdentifiers(v1, v2 string) int {
	for v1 != "" && v2 != "" {
		var part1, part2 string
		part1, v1, _ = strings.Cut(v1, ".")
		part2, v2, _ = strings.Cut(v2, ".")
		numeric1 := part1 != "" && strings.Trim(part1, "0123456789") == ""
		numeric2 := part2 != "" && strings.Trim(part2, "0123456789") == ""
		if numeric1 && numeric2 {
			if order := cmp.Compare(len(part1), len(part2)); order != 0 {
				return order
			}
		} else if numeric1 != numeric2 {
			if numeric1 {
				return -1
			}
			return 1
		}
		if order := strings.Compare(part1, part2); order != 0 {
			return order
		}
	}
	if v1 != "" {
		return 1
	}
	if v2 != "" {
		return -1
	}
	return 0
}
