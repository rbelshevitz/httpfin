package fingerprint

import (
	"net/http"
	"strings"
)

type DeviceInfo struct {
	Class      string
	Platform   string
	Signal     string
	Confidence string
}

// DeviceFromRequest classifies the client from passive HTTP signals. It does
// not claim to identify physical hardware: emulators, desktop mobile mode and
// spoofed headers remain possible.
func DeviceFromRequest(ua string, headers http.Header) DeviceInfo {
	values := make(map[string]string, len(headers))
	for key, list := range headers {
		if len(list) > 0 {
			values[strings.ToLower(key)] = list[0]
		}
	}
	return DeviceFromSignals(ua, values)
}

func DeviceFromSignals(ua string, headers map[string]string) DeviceInfo {
	uaClass, uaPlatform := deviceFromUA(ua)
	chMobile := strings.TrimSpace(headers["sec-ch-ua-mobile"])
	chPlatform := normalizePlatform(headers["sec-ch-ua-platform"])
	chClass := ""
	if chMobile == "?1" {
		chClass = "mobile"
	} else if chMobile == "?0" {
		chClass = "desktop"
		if strings.EqualFold(chPlatform, "Android") {
			chClass = "tablet"
		}
	}
	if form := strings.ToLower(headers["sec-ch-ua-form-factors"]); strings.Contains(form, "mobile") {
		chClass = "mobile"
	} else if strings.Contains(form, "tablet") {
		chClass = "tablet"
	}

	class, platform := uaClass, uaPlatform
	signal := "ua"
	confidence := "medium"
	if chClass != "" || chPlatform != "" {
		signal = "client_hints"
		if class != "" || platform != "" {
			signal = "ua+client_hints"
		}
		if chClass != "" && class != "" && chClass != class {
			class = "unknown"
			confidence = "low"
		} else if chClass != "" {
			class = chClass
		}
		if chPlatform != "" && platform != "" && !strings.EqualFold(chPlatform, platform) {
			platform = "unknown"
			confidence = "low"
		} else if chPlatform != "" {
			platform = chPlatform
		}
		if confidence != "low" {
			confidence = "high"
		}
	}
	if class == "" {
		class = "unknown"
		confidence = "low"
	}
	if platform == "" {
		platform = "unknown"
	}
	return DeviceInfo{Class: class, Platform: platform, Signal: signal, Confidence: confidence}
}

func deviceFromUA(ua string) (string, string) {
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "ipad"):
		return "tablet", "iPadOS"
	case strings.Contains(lower, "iphone"), strings.Contains(lower, "ipod"):
		return "mobile", "iOS"
	case strings.Contains(lower, "android"):
		if strings.Contains(lower, "mobile") {
			return "mobile", "Android"
		}
		return "tablet", "Android"
	case strings.Contains(lower, "windows phone"):
		return "mobile", "Windows Phone"
	case strings.Contains(lower, "windows"):
		return "desktop", "Windows"
	case strings.Contains(lower, "macintosh"), strings.Contains(lower, "mac os x"):
		return "desktop", "macOS"
	case strings.Contains(lower, "linux"):
		return "desktop", "Linux"
	default:
		return "", ""
	}
}

func normalizePlatform(value string) string {
	value = strings.Trim(strings.TrimSpace(value), `"`)
	switch strings.ToLower(value) {
	case "android":
		return "Android"
	case "ios":
		return "iOS"
	case "ipados":
		return "iPadOS"
	case "windows":
		return "Windows"
	case "macos":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return value
	}
}
