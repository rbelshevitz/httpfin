package fingerprint

import "testing"

func TestDeviceFromSignals(t *testing.T) {
	tests := []struct {
		name, ua                            string
		headers                             map[string]string
		class, platform, signal, confidence string
	}{
		{"android chrome", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120 Mobile Safari/537.36", nil, "mobile", "Android", "ua", "medium"},
		{"iphone safari", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1", nil, "mobile", "iOS", "ua", "medium"},
		{"android hints", "Mozilla/5.0 Chrome/120", map[string]string{"sec-ch-ua-mobile": "?1", "sec-ch-ua-platform": `"Android"`}, "mobile", "Android", "client_hints", "high"},
		{"android tablet", "Mozilla/5.0 (Linux; Android 14; Pixel C) AppleWebKit/537.36 Chrome/120 Safari/537.36", nil, "tablet", "Android", "ua", "medium"},
		{"conflict", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", map[string]string{"sec-ch-ua-mobile": "?0", "sec-ch-ua-platform": `"Windows"`}, "unknown", "unknown", "ua+client_hints", "low"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DeviceFromSignals(tt.ua, tt.headers)
			if got.Class != tt.class || got.Platform != tt.platform || got.Signal != tt.signal || got.Confidence != tt.confidence {
				t.Fatalf("got %#v, want class=%q platform=%q signal=%q confidence=%q", got, tt.class, tt.platform, tt.signal, tt.confidence)
			}
		})
	}
}
