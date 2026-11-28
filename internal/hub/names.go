package hub

import "strings"

// ShortName deriva um nome curto do user agent: "iPhone Safari", "Android Chrome", "Desktop Firefox"...
func ShortName(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	var dev string
	switch {
	case has("iPhone") || has("iPod"):
		dev = "iPhone"
	case has("iPad"):
		dev = "iPad"
	case has("Android"):
		dev = "Android"
	case ua == "":
		return "Desconhecido"
	default:
		dev = "Desktop"
	}
	var browser string
	switch {
	case has("CriOS"):
		browser = "Chrome"
	case has("FxiOS") || has("Firefox"):
		browser = "Firefox"
	case has("EdgiOS") || has("EdgA") || has("Edg/"):
		browser = "Edge"
	case has("SamsungBrowser"):
		browser = "Samsung Internet"
	case has("OPR/") || has("OPiOS"):
		browser = "Opera"
	case has("Chrome") || has("Chromium"):
		browser = "Chrome"
	case has("Safari"):
		browser = "Safari"
	default:
		browser = "Browser"
	}
	return dev + " " + browser
}
