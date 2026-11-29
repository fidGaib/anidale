package user

import (
	"net"
	"regexp"
	"strings"
)

// UserAgent — что понятно человеку из заголовка User-Agent: браузер, система, телефон ли это.
type UserAgent struct {
	Browser string
	OS      string
	Mobile  bool
}

// Порядок важен: Edge, Opera и Яндекс.Браузер притворяются Chrome, Chrome — Safari.
var browsers = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Яндекс Браузер", regexp.MustCompile(`YaBrowser/(\d+)`)},
	{"Edge", regexp.MustCompile(`Edg(?:e|A|iOS)?/(\d+)`)},
	{"Opera", regexp.MustCompile(`(?:OPR|Opera)/(\d+)`)},
	{"Samsung Internet", regexp.MustCompile(`SamsungBrowser/(\d+)`)},
	{"Firefox", regexp.MustCompile(`(?:Firefox|FxiOS)/(\d+)`)},
	{"Chrome", regexp.MustCompile(`(?:Chrome|CriOS)/(\d+)`)},
	{"Safari", regexp.MustCompile(`Version/(\d+)[\d.]* (?:Mobile/\S+ )?Safari/`)},
}

var (
	reAndroid = regexp.MustCompile(`Android (\d+)`)
	reIOS     = regexp.MustCompile(`OS (\d+)[_\d]* like Mac OS X`)
)

// ParseUserAgent разбирает User-Agent. Незнакомое — «Неизвестный браузер» / «Неизвестное устройство».
func ParseUserAgent(ua string) UserAgent {
	out := UserAgent{Browser: "Неизвестный браузер", OS: "Неизвестное устройство"}
	if strings.TrimSpace(ua) == "" {
		return out
	}
	for _, b := range browsers {
		if m := b.re.FindStringSubmatch(ua); m != nil {
			out.Browser = b.name + " " + m[1]
			break
		}
	}
	switch {
	case strings.Contains(ua, "iPhone"):
		out.OS, out.Mobile = withVersion("iPhone, iOS", reIOS, ua), true
	case strings.Contains(ua, "iPad"):
		out.OS, out.Mobile = withVersion("iPad, iPadOS", reIOS, ua), true
	case strings.Contains(ua, "Android"):
		out.OS, out.Mobile = withVersion("Android", reAndroid, ua), true
	case strings.Contains(ua, "Windows"):
		out.OS = "Windows"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		out.OS = "macOS"
	case strings.Contains(ua, "CrOS"):
		out.OS = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		out.OS = "Linux"
	}
	if strings.Contains(ua, "Mobile") && !out.Mobile && out.OS == "Неизвестное устройство" {
		out.Mobile = true
	}
	return out
}

func withVersion(name string, re *regexp.Regexp, ua string) string {
	if m := re.FindStringSubmatch(ua); m != nil {
		return name + " " + m[1]
	}
	return name
}

// MaskIP прячет конец адреса: владельцу достаточно узнать сеть, а целиком адрес не показываем.
// IPv4 — 93.184.*.*, IPv6 — первые две группы.
func MaskIP(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return "Неизвестно"
	}
	if v4 := parsed.To4(); v4 != nil {
		parts := strings.Split(v4.String(), ".")
		return parts[0] + "." + parts[1] + ".*.*"
	}
	groups := strings.Split(parsed.String(), ":")
	if len(groups) < 2 {
		return "Неизвестно"
	}
	return groups[0] + ":" + groups[1] + ":*"
}
