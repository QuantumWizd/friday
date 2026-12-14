package worldtools

import "strings"

// Countries Friday knows by name (ISO alpha-2 → English name). The daily
// "country of the day" rotates through this list.
var Countries = []struct{ Code, Name string }{
	{"IN", "India"}, {"US", "United States"}, {"GB", "United Kingdom"}, {"JP", "Japan"}, {"DE", "Germany"},
	{"FR", "France"}, {"BR", "Brazil"}, {"AU", "Australia"}, {"CA", "Canada"}, {"CN", "China"},
	{"RU", "Russia"}, {"ZA", "South Africa"}, {"EG", "Egypt"}, {"NG", "Nigeria"}, {"KE", "Kenya"},
	{"MX", "Mexico"}, {"AR", "Argentina"}, {"CL", "Chile"}, {"PE", "Peru"}, {"CO", "Colombia"},
	{"IT", "Italy"}, {"ES", "Spain"}, {"PT", "Portugal"}, {"NL", "Netherlands"}, {"BE", "Belgium"},
	{"CH", "Switzerland"}, {"AT", "Austria"}, {"SE", "Sweden"}, {"NO", "Norway"}, {"FI", "Finland"},
	{"DK", "Denmark"}, {"IE", "Ireland"}, {"PL", "Poland"}, {"GR", "Greece"}, {"TR", "Turkey"},
	{"SA", "Saudi Arabia"}, {"AE", "United Arab Emirates"}, {"IL", "Israel"}, {"IR", "Iran"}, {"PK", "Pakistan"},
	{"BD", "Bangladesh"}, {"LK", "Sri Lanka"}, {"NP", "Nepal"}, {"TH", "Thailand"}, {"VN", "Vietnam"},
	{"ID", "Indonesia"}, {"MY", "Malaysia"}, {"SG", "Singapore"}, {"PH", "Philippines"}, {"KR", "South Korea"},
	{"NZ", "New Zealand"}, {"IS", "Iceland"}, {"UA", "Ukraine"}, {"MA", "Morocco"}, {"ET", "Ethiopia"},
	{"GH", "Ghana"}, {"CU", "Cuba"}, {"UY", "Uruguay"}, {"MN", "Mongolia"}, {"BT", "Bhutan"},
}

var aliases = map[string]string{
	"usa": "US", "america": "US", "united states of america": "US", "uk": "GB", "britain": "GB", "england": "GB",
	"great britain": "GB", "uae": "AE", "emirates": "AE", "korea": "KR", "holland": "NL", "turkiye": "TR", "russian federation": "RU",
}

// ResolveCountry accepts an English name, a common alias or an ISO alpha-2
// code and returns the code and canonical name.
func ResolveCountry(q string) (code, name string, ok bool) {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return "", "", false
	}
	if c, found := aliases[q]; found {
		q = strings.ToLower(c)
	}
	for _, c := range Countries {
		if strings.ToLower(c.Code) == q || strings.ToLower(c.Name) == q {
			return c.Code, c.Name, true
		}
	}
	for _, c := range Countries { // "the republic of india", "india please"
		if strings.Contains(q, strings.ToLower(c.Name)) {
			return c.Code, c.Name, true
		}
	}
	return "", "", false
}
