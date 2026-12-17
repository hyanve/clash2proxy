package core

import (
	"regexp"
	"strings"
)

type regionRule struct {
	code     string
	keywords []string
	regex    *regexp.Regexp
}

var regionRules = []regionRule{
	{code: "HK", keywords: []string{"🇭🇰", "香港", "hong kong", "hongkong", "hkbn", "hkt", "pccw", "hgc"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])hk([0-9\s\-_]|$)`)},
	{code: "TW", keywords: []string{"🇹🇼", "台湾", "台灣", "taiwan", "台北", "taipei", "hinet"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])tw([0-9\s\-_]|$)`)},
	{code: "MO", keywords: []string{"🇲🇴", "澳门", "澳門", "macau", "macao"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])mo([0-9\s\-_]|$)`)},
	{code: "JP", keywords: []string{"🇯🇵", "日本", "japan", "东京", "東京", "tokyo", "大阪", "osaka", "iij", "softbank", "sakura"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])jp([0-9\s\-_]|$)`)},
	{code: "KR", keywords: []string{"🇰🇷", "韩国", "韓國", "korea", "首尔", "首爾", "seoul", "春川"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])kr([0-9\s\-_]|$)`)},
	{code: "SG", keywords: []string{"🇸🇬", "新加坡", "狮城", "獅城", "singapore"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])sg([0-9\s\-_]|$)`)},
	{code: "US", keywords: []string{"🇺🇸", "美国", "美國", "united states", "america", "los angeles", "洛杉矶", "圣何塞", "san jose", "西雅图", "seattle", "纽约", "new york", "硅谷", "silicon", "dallas", "chicago", "miami", "phoenix", "ashburn", "oregon"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])us([0-9\s\-_]|$)`)},
	{code: "GB", keywords: []string{"🇬🇧", "英国", "英國", "united kingdom", "britain", "london", "伦敦"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])(uk|gb)([0-9\s\-_]|$)`)},
	{code: "DE", keywords: []string{"🇩🇪", "德国", "德國", "germany", "法兰克福", "frankfurt", "berlin"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])de([0-9\s\-_]|$)`)},
	{code: "FR", keywords: []string{"🇫🇷", "法国", "法國", "france", "paris", "巴黎"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])fr([0-9\s\-_]|$)`)},
	{code: "NL", keywords: []string{"🇳🇱", "荷兰", "荷蘭", "netherlands", "amsterdam", "阿姆斯特丹"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])nl([0-9\s\-_]|$)`)},
	{code: "CA", keywords: []string{"🇨🇦", "加拿大", "canada", "toronto", "多伦多", "vancouver", "温哥华", "montreal"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ca([0-9\s\-_]|$)`)},
	{code: "AU", keywords: []string{"🇦🇺", "澳大利亚", "澳洲", "australia", "sydney", "悉尼", "melbourne"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])au([0-9\s\-_]|$)`)},
	{code: "IN", keywords: []string{"🇮🇳", "印度", "india", "mumbai", "孟买"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])in([0-9\s\-_]|$)`)},
	{code: "TR", keywords: []string{"🇹🇷", "土耳其", "turkey", "istanbul"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])tr([0-9\s\-_]|$)`)},
	{code: "RU", keywords: []string{"🇷🇺", "俄罗斯", "俄羅斯", "russia", "moscow", "莫斯科"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ru([0-9\s\-_]|$)`)},
	{code: "MY", keywords: []string{"🇲🇾", "马来西亚", "馬來西亞", "malaysia", "吉隆坡"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])my([0-9\s\-_]|$)`)},
	{code: "TH", keywords: []string{"🇹🇭", "泰国", "泰國", "thailand", "曼谷", "bangkok"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])th([0-9\s\-_]|$)`)},
	{code: "VN", keywords: []string{"🇻🇳", "越南", "vietnam"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])vn([0-9\s\-_]|$)`)},
	{code: "PH", keywords: []string{"🇵🇭", "菲律宾", "菲律賓", "philippines", "manila"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ph([0-9\s\-_]|$)`)},
	{code: "ID", keywords: []string{"🇮🇩", "印尼", "印度尼西亚", "indonesia", "jakarta"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])id([0-9\s\-_]|$)`)},
	{code: "BR", keywords: []string{"🇧🇷", "巴西", "brazil", "sao paulo"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])br([0-9\s\-_]|$)`)},
	{code: "AR", keywords: []string{"🇦🇷", "阿根廷", "argentina"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ar([0-9\s\-_]|$)`)},
	{code: "IT", keywords: []string{"🇮🇹", "意大利", "italy", "milan"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])it([0-9\s\-_]|$)`)},
	{code: "ES", keywords: []string{"🇪🇸", "西班牙", "spain", "madrid"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])es([0-9\s\-_]|$)`)},
	{code: "CH", keywords: []string{"🇨🇭", "瑞士", "switzerland", "zurich"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ch([0-9\s\-_]|$)`)},
	{code: "SE", keywords: []string{"🇸🇪", "瑞典", "sweden", "stockholm"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])se([0-9\s\-_]|$)`)},
	{code: "PL", keywords: []string{"🇵🇱", "波兰", "波蘭", "poland", "warsaw"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])pl([0-9\s\-_]|$)`)},
	{code: "IE", keywords: []string{"🇮🇪", "爱尔兰", "愛爾蘭", "ireland", "dublin"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ie([0-9\s\-_]|$)`)},
	{code: "AE", keywords: []string{"🇦🇪", "阿联酋", "迪拜", "dubai", "uae"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])ae([0-9\s\-_]|$)`)},
	{code: "ZA", keywords: []string{"🇿🇦", "南非", "south africa"}, regex: regexp.MustCompile(`(?i)(^|[^a-z])za([0-9\s\-_]|$)`)},
}

// ParseRegionFromName extracts an ISO-3166-1 alpha-2 country code from a Clash node name.
func ParseRegionFromName(name string) string {
	lower := strings.ToLower(name)
	for _, r := range regionRules {
		for _, kw := range r.keywords {
			if strings.Contains(lower, kw) {
				return r.code
			}
		}
		if r.regex != nil && r.regex.MatchString(name) {
			return r.code
		}
	}
	return "OTHER"
}

// NormalizeRegion normalizes common region aliases (e.g. "UK" -> "GB", lowercase -> uppercase).
func NormalizeRegion(r string) string {
	r = strings.ToUpper(strings.TrimSpace(r))
	if r == "UK" {
		return "GB"
	}
	return r
}
