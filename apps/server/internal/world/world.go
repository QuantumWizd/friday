// Package world talks to the public data APIs behind Friday's World and Sky
// pages: REST Countries, OpenWeather, NewsAPI and NASA (plus World Bank and
// Google News as key-free fallbacks). API keys stay on the server.
package world

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type Config struct {
	RestCountriesKey string // RESTCOUNTRIES_API_KEY (api.restcountries.com v5)
	OpenWeatherKey   string // OPENWEATHER_API_KEY
	NewsAPIKey       string // NEWSAPI_KEY
	NASAKey          string // NASA_API_KEY (DEMO_KEY when empty)
}

type Client struct {
	cfg  Config
	http *http.Client

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	v   any
	exp time.Time
}

func New(cfg Config) *Client {
	if cfg.NASAKey == "" {
		cfg.NASAKey = "DEMO_KEY"
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 20 * time.Second}, cache: map[string]cacheEntry{}}
}

// Status says which providers have keys (shown on the pages).
func (c *Client) Status() map[string]any {
	return map[string]any{
		"restcountries": c.cfg.RestCountriesKey != "",
		"openweather":   c.cfg.OpenWeatherKey != "",
		"newsapi":       c.cfg.NewsAPIKey != "",
		"nasa":          c.cfg.NASAKey != "DEMO_KEY",
	}
}

// cached runs fn once per key per ttl.
func cached[T any](c *Client, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && time.Now().Before(e.exp) {
		c.mu.Unlock()
		return e.v.(T), nil
	}
	c.mu.Unlock()
	v, err := fn()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	if len(c.cache) > 2000 { // crude bound
		c.cache = map[string]cacheEntry{}
	}
	c.cache[key] = cacheEntry{v, time.Now().Add(ttl)}
	c.mu.Unlock()
	return v, nil
}

func (c *Client) get(ctx context.Context, u string, hdr map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Friday/1.0 (personal assistant)")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != 200 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return fmt.Errorf("%s: HTTP %d %s", hostOf(u), resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	if b, ok := out.(*[]byte); ok {
		*b = body
		return nil
	}
	return json.Unmarshal(body, out)
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return "upstream"
}

// ── countries ─────────────────────────────────────────────────────────────

type Language struct {
	Name   string `json:"name"`
	Native string `json:"native,omitempty"`
}

type Currency struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Symbol string `json:"symbol,omitempty"`
}

type Country struct {
	Code          string     `json:"code"` // ISO alpha-2
	Code3         string     `json:"code3,omitempty"`
	Name          string     `json:"name"`
	Official      string     `json:"official,omitempty"`
	Capital       string     `json:"capital,omitempty"`
	CapitalLat    float64    `json:"capital_lat,omitempty"`
	CapitalLng    float64    `json:"capital_lng,omitempty"`
	Lat           float64    `json:"lat,omitempty"`
	Lng           float64    `json:"lng,omitempty"`
	Population    float64    `json:"population,omitempty"`
	PopulationYr  string     `json:"population_year,omitempty"` // when from World Bank
	PopulationSrc string     `json:"population_source,omitempty"`
	AreaKm2       float64    `json:"area_km2,omitempty"`
	Region        string     `json:"region,omitempty"`
	Subregion     string     `json:"subregion,omitempty"`
	Income        string     `json:"income_level,omitempty"`
	Languages     []Language `json:"languages"`
	Currencies    []Currency `json:"currencies"`
	Timezones     []string   `json:"timezones"`
	Borders       []string   `json:"borders"`
	FlagSVG       string     `json:"flag_svg,omitempty"`
	FlagPNG       string     `json:"flag_png,omitempty"`
	FlagEmoji     string     `json:"flag_emoji,omitempty"`
	Sources       []string   `json:"sources"`
}

// Country returns facts for an ISO alpha-2 code. REST Countries (v5, needs a
// key) is the main source; the World Bank fills in population, capital and
// coordinates — and everything else when REST Countries isn't configured.
func (c *Client) Country(ctx context.Context, code string) (*Country, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 2 {
		return nil, errors.New("country code must be ISO alpha-2, e.g. IN")
	}
	return cached(c, "country:"+code, 12*time.Hour, func() (*Country, error) {
		out := &Country{Code: code, Languages: []Language{}, Currencies: []Currency{}, Timezones: []string{}, Borders: []string{}, Sources: []string{}}
		var rcErr error
		if c.cfg.RestCountriesKey != "" {
			rcErr = c.restCountry(ctx, code, out)
			if rcErr == nil {
				out.Sources = append(out.Sources, "REST Countries")
			}
		}
		wbErr := c.worldBankCountry(ctx, code, out)
		if out.Name == "" {
			if rcErr != nil {
				return nil, rcErr
			}
			if wbErr != nil {
				return nil, wbErr
			}
			return nil, fmt.Errorf("no data for %s", code)
		}
		return out, nil
	})
}

func (c *Client) restCountry(ctx context.Context, code string, out *Country) error {
	var raw struct {
		Data struct {
			Objects []map[string]any `json:"objects"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	u := "https://api.restcountries.com/countries/v5/codes.alpha_2/" + url.PathEscape(code)
	if err := c.get(ctx, u, map[string]string{"Authorization": "Bearer " + c.cfg.RestCountriesKey}, &raw); err != nil {
		return err
	}
	if len(raw.Data.Objects) == 0 {
		if len(raw.Errors) > 0 {
			return errors.New("REST Countries: " + raw.Errors[0].Message)
		}
		return errors.New("REST Countries: not found")
	}
	o := raw.Data.Objects[0]
	out.Name = str(dig(o, "names", "common"))
	out.Official = str(dig(o, "names", "official"))
	out.Code3 = str(dig(o, "codes", "alpha_3"))
	out.Region = str(o["region"])
	out.Subregion = str(o["subregion"])
	out.Population = num(o["population"])
	if out.Population > 0 {
		out.PopulationSrc = "REST Countries"
	}
	out.AreaKm2 = num(dig(o, "area", "kilometers"))
	out.Lat, out.Lng = latLng(o["coordinates"])
	out.FlagSVG = str(dig(o, "flag", "url_svg"))
	out.FlagPNG = str(dig(o, "flag", "url_png"))
	out.FlagEmoji = str(dig(o, "flag", "emoji"))
	if caps, ok := o["capitals"].([]any); ok {
		for _, ci := range caps {
			cm, _ := ci.(map[string]any)
			if cm == nil {
				continue
			}
			primary, _ := dig(cm, "attributes", "primary").(bool)
			if out.Capital == "" || primary {
				out.Capital = str(cm["name"])
				out.CapitalLat, out.CapitalLng = latLng(cm["coordinates"])
			}
		}
	}
	for _, l := range list(o["languages"]) {
		if m, ok := l.(map[string]any); ok {
			name := firstStr(m, "name", "english_name", "name_en", "english", "label")
			if name == "" {
				name = anyStr(m)
			}
			if name != "" {
				out.Languages = append(out.Languages, Language{Name: name, Native: firstStr(m, "native_name", "native", "name_native")})
			}
		} else if s := str(l); s != "" {
			out.Languages = append(out.Languages, Language{Name: s})
		}
	}
	switch cur := o["currencies"].(type) {
	case map[string]any: // {"INR": {"name":..,"symbol":..}} or a single currency object
		if firstStr(cur, "name") != "" {
			out.Currencies = append(out.Currencies, Currency{Code: firstStr(cur, "code", "iso_4217", "iso"), Name: firstStr(cur, "name"), Symbol: firstStr(cur, "symbol")})
			break
		}
		keys := make([]string, 0, len(cur))
		for k := range cur {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m, _ := cur[k].(map[string]any)
			out.Currencies = append(out.Currencies, Currency{Code: k, Name: firstStr(m, "name"), Symbol: firstStr(m, "symbol")})
		}
	case []any:
		for _, ci := range cur {
			if m, ok := ci.(map[string]any); ok {
				out.Currencies = append(out.Currencies, Currency{Code: firstStr(m, "code", "iso_4217", "iso"), Name: firstStr(m, "name"), Symbol: firstStr(m, "symbol")})
			}
		}
	}
	for _, t := range list(o["timezones"]) {
		if s := str(t); s != "" {
			out.Timezones = append(out.Timezones, s)
		}
	}
	for _, b := range list(o["borders"]) {
		if s := str(b); s != "" {
			out.Borders = append(out.Borders, s)
		}
	}
	return nil
}

func (c *Client) worldBankCountry(ctx context.Context, code string, out *Country) error {
	var meta []json.RawMessage
	if err := c.get(ctx, "https://api.worldbank.org/v2/country/"+url.PathEscape(code)+"?format=json", nil, &meta); err != nil {
		return err
	}
	if len(meta) < 2 {
		return errors.New("World Bank: unknown country")
	}
	var rows []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		CapitalCity string `json:"capitalCity"`
		Longitude   string `json:"longitude"`
		Latitude    string `json:"latitude"`
		Region      struct {
			Value string `json:"value"`
		} `json:"region"`
		IncomeLevel struct {
			Value string `json:"value"`
		} `json:"incomeLevel"`
	}
	if err := json.Unmarshal(meta[1], &rows); err != nil || len(rows) == 0 {
		return errors.New("World Bank: unknown country")
	}
	r := rows[0]
	used := false
	if out.Name == "" {
		out.Name, used = r.Name, true
	}
	if out.Code3 == "" {
		out.Code3 = r.ID
	}
	if out.Capital == "" && r.CapitalCity != "" {
		out.Capital, used = r.CapitalCity, true
	}
	if out.CapitalLat == 0 && out.CapitalLng == 0 && r.Latitude != "" {
		out.CapitalLat, out.CapitalLng = num(r.Latitude), num(r.Longitude)
	}
	if out.Region == "" {
		out.Region = strings.TrimSpace(r.Region.Value)
	}
	if r.IncomeLevel.Value != "" && r.IncomeLevel.Value != "Aggregates" {
		out.Income = r.IncomeLevel.Value
	}
	if out.Population == 0 {
		var pop []json.RawMessage
		if c.get(ctx, "https://api.worldbank.org/v2/country/"+url.PathEscape(code)+"/indicator/SP.POP.TOTL?format=json&mrnev=1", nil, &pop) == nil && len(pop) >= 2 {
			var vals []struct {
				Date  string   `json:"date"`
				Value *float64 `json:"value"`
			}
			if json.Unmarshal(pop[1], &vals) == nil && len(vals) > 0 && vals[0].Value != nil {
				out.Population, out.PopulationYr, out.PopulationSrc, used = *vals[0].Value, vals[0].Date, "World Bank", true
			}
		}
	}
	if used {
		out.Sources = append(out.Sources, "World Bank")
	}
	return nil
}

// ── weather ───────────────────────────────────────────────────────────────

type Weather struct {
	Place       string        `json:"place"`
	Temp        float64       `json:"temp"`
	FeelsLike   float64       `json:"feels_like"`
	Min         float64       `json:"min"`
	Max         float64       `json:"max"`
	Humidity    float64       `json:"humidity"`
	Pressure    float64       `json:"pressure"`
	Wind        float64       `json:"wind"` // m/s
	WindDeg     float64       `json:"wind_deg"`
	Clouds      float64       `json:"clouds"`
	Visibility  float64       `json:"visibility"`
	Main        string        `json:"main"`
	Description string        `json:"description"`
	Icon        string        `json:"icon"`
	Sunrise     int64         `json:"sunrise"`
	Sunset      int64         `json:"sunset"`
	TZOffset    int           `json:"tz_offset"` // seconds from UTC at that place
	Daily       []WeatherDay  `json:"daily"`
	Hourly      []WeatherSlot `json:"hourly"`
	Updated     time.Time     `json:"updated"`
}

type WeatherDay struct {
	Date string  `json:"date"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Main string  `json:"main"`
	Icon string  `json:"icon"`
	Pop  float64 `json:"pop"` // chance of rain 0..1
}

type WeatherSlot struct {
	Time int64   `json:"time"`
	Temp float64 `json:"temp"`
	Icon string  `json:"icon"`
	Pop  float64 `json:"pop"`
}

var ErrNoKey = errors.New("missing API key")

// Weather returns current conditions plus a 5-day outlook (OpenWeather free tier).
func (c *Client) Weather(ctx context.Context, lat, lon float64) (*Weather, error) {
	if c.cfg.OpenWeatherKey == "" {
		return nil, fmt.Errorf("%w: add OPENWEATHER_API_KEY to apps/server/.env", ErrNoKey)
	}
	key := fmt.Sprintf("wx:%.2f,%.2f", lat, lon)
	return cached(c, key, 10*time.Minute, func() (*Weather, error) {
		q := url.Values{"lat": {fmt.Sprintf("%.4f", lat)}, "lon": {fmt.Sprintf("%.4f", lon)}, "units": {"metric"}, "appid": {c.cfg.OpenWeatherKey}}
		var cur struct {
			Name    string `json:"name"`
			Weather []struct {
				Main, Description, Icon string
			} `json:"weather"`
			Main struct {
				Temp      float64 `json:"temp"`
				FeelsLike float64 `json:"feels_like"`
				TempMin   float64 `json:"temp_min"`
				TempMax   float64 `json:"temp_max"`
				Humidity  float64 `json:"humidity"`
				Pressure  float64 `json:"pressure"`
			} `json:"main"`
			Wind struct {
				Speed float64 `json:"speed"`
				Deg   float64 `json:"deg"`
			} `json:"wind"`
			Clouds struct {
				All float64 `json:"all"`
			} `json:"clouds"`
			Visibility float64 `json:"visibility"`
			Sys        struct {
				Sunrise int64 `json:"sunrise"`
				Sunset  int64 `json:"sunset"`
			} `json:"sys"`
			Timezone int `json:"timezone"`
		}
		if err := c.get(ctx, "https://api.openweathermap.org/data/2.5/weather?"+q.Encode(), nil, &cur); err != nil {
			return nil, err
		}
		w := &Weather{Place: cur.Name, Temp: cur.Main.Temp, FeelsLike: cur.Main.FeelsLike, Min: cur.Main.TempMin, Max: cur.Main.TempMax,
			Humidity: cur.Main.Humidity, Pressure: cur.Main.Pressure, Wind: cur.Wind.Speed, WindDeg: cur.Wind.Deg, Clouds: cur.Clouds.All,
			Visibility: cur.Visibility, Sunrise: cur.Sys.Sunrise, Sunset: cur.Sys.Sunset, TZOffset: cur.Timezone, Updated: time.Now(),
			Daily: []WeatherDay{}, Hourly: []WeatherSlot{}}
		if len(cur.Weather) > 0 {
			w.Main, w.Description, w.Icon = cur.Weather[0].Main, cur.Weather[0].Description, cur.Weather[0].Icon
		}

		var fc struct {
			List []struct {
				Dt   int64 `json:"dt"`
				Main struct {
					Temp    float64 `json:"temp"`
					TempMin float64 `json:"temp_min"`
					TempMax float64 `json:"temp_max"`
				} `json:"main"`
				Weather []struct {
					Main, Icon string
				} `json:"weather"`
				Pop float64 `json:"pop"`
			} `json:"list"`
		}
		if err := c.get(ctx, "https://api.openweathermap.org/data/2.5/forecast?"+q.Encode(), nil, &fc); err == nil {
			loc := time.FixedZone("local", w.TZOffset)
			byDay := map[string]*WeatherDay{}
			var order []string
			for i, s := range fc.List {
				icon, main := "", ""
				if len(s.Weather) > 0 {
					icon, main = s.Weather[0].Icon, s.Weather[0].Main
				}
				if i < 8 {
					w.Hourly = append(w.Hourly, WeatherSlot{Time: s.Dt, Temp: s.Main.Temp, Icon: icon, Pop: s.Pop})
				}
				t := time.Unix(s.Dt, 0).In(loc)
				d := t.Format("2006-01-02")
				day, ok := byDay[d]
				if !ok {
					day = &WeatherDay{Date: d, Min: s.Main.TempMin, Max: s.Main.TempMax, Main: main, Icon: icon}
					byDay[d] = day
					order = append(order, d)
				}
				if s.Main.TempMin < day.Min {
					day.Min = s.Main.TempMin
				}
				if s.Main.TempMax > day.Max {
					day.Max = s.Main.TempMax
				}
				if s.Pop > day.Pop {
					day.Pop = s.Pop
				}
				if h := t.Hour(); h >= 11 && h <= 14 && icon != "" { // midday icon represents the day
					day.Icon, day.Main = strings.Replace(icon, "n", "d", 1), main
				}
			}
			for _, d := range order {
				w.Daily = append(w.Daily, *byDay[d])
			}
			if len(w.Daily) > 6 {
				w.Daily = w.Daily[:6]
			}
		}
		return w, nil
	})
}

// ── news ──────────────────────────────────────────────────────────────────

type Article struct {
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Source      string    `json:"source"`
	Description string    `json:"description,omitempty"`
	Image       string    `json:"image,omitempty"`
	Published   time.Time `json:"published"`
}

type News struct {
	Articles []Article `json:"articles"`
	Provider string    `json:"provider"`
	Note     string    `json:"note,omitempty"`
}

// News returns recent headlines about a country: NewsAPI when a key is set
// (top headlines for the country, else a search by name), otherwise Google
// News RSS so the panel still works without a key.
func (c *Client) News(ctx context.Context, code, name string) (*News, error) {
	code, name = strings.ToLower(strings.TrimSpace(code)), strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("country name required")
	}
	return cached(c, "news:"+code+":"+name, 15*time.Minute, func() (*News, error) {
		if c.cfg.NewsAPIKey != "" {
			n, err := c.newsAPI(ctx, code, name)
			if err == nil && len(n.Articles) > 0 {
				return n, nil
			}
			g, gerr := c.googleNews(ctx, name)
			if gerr != nil {
				if err != nil {
					return nil, err
				}
				return n, nil
			}
			if err != nil {
				g.Note = "NewsAPI: " + err.Error()
			}
			return g, nil
		}
		g, err := c.googleNews(ctx, name)
		if err != nil {
			return nil, err
		}
		g.Note = "Add NEWSAPI_KEY to use NewsAPI"
		return g, nil
	})
}

func (c *Client) newsAPI(ctx context.Context, code, name string) (*News, error) {
	type resp struct {
		Status   string `json:"status"`
		Message  string `json:"message"`
		Articles []struct {
			Source struct {
				Name string `json:"name"`
			} `json:"source"`
			Title       string    `json:"title"`
			Description string    `json:"description"`
			URL         string    `json:"url"`
			URLToImage  string    `json:"urlToImage"`
			PublishedAt time.Time `json:"publishedAt"`
		} `json:"articles"`
	}
	hdr := map[string]string{"X-Api-Key": c.cfg.NewsAPIKey}
	conv := func(r resp) *News {
		n := &News{Provider: "NewsAPI", Articles: []Article{}}
		for _, a := range r.Articles {
			if a.Title == "" || a.Title == "[Removed]" {
				continue
			}
			n.Articles = append(n.Articles, Article{Title: a.Title, URL: a.URL, Source: a.Source.Name, Description: a.Description, Image: a.URLToImage, Published: a.PublishedAt})
		}
		return n
	}
	var top resp
	if err := c.get(ctx, "https://newsapi.org/v2/top-headlines?"+url.Values{"country": {code}, "pageSize": {"12"}}.Encode(), hdr, &top); err == nil && len(top.Articles) > 0 {
		return conv(top), nil
	}
	var all resp
	q := url.Values{"q": {`"` + name + `"`}, "searchIn": {"title"}, "sortBy": {"publishedAt"}, "language": {"en"}, "pageSize": {"12"}}
	if err := c.get(ctx, "https://newsapi.org/v2/everything?"+q.Encode(), hdr, &all); err != nil {
		return nil, err
	}
	return conv(all), nil
}

func (c *Client) googleNews(ctx context.Context, name string) (*News, error) {
	var body []byte
	u := "https://news.google.com/rss/search?" + url.Values{"q": {name + " when:3d"}, "hl": {"en-IN"}, "gl": {"IN"}, "ceid": {"IN:en"}}.Encode()
	if err := c.get(ctx, u, map[string]string{"Accept": "application/rss+xml"}, &body); err != nil {
		return nil, err
	}
	var rss struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
			Source  string `xml:"source"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, fmt.Errorf("google news: %w", err)
	}
	n := &News{Provider: "Google News", Articles: []Article{}}
	for _, it := range rss.Items {
		if len(n.Articles) >= 12 {
			break
		}
		t, _ := time.Parse(time.RFC1123, it.PubDate)
		title := it.Title
		if it.Source != "" {
			title = strings.TrimSuffix(title, " - "+it.Source)
		}
		n.Articles = append(n.Articles, Article{Title: title, URL: it.Link, Source: it.Source, Published: t})
	}
	return n, nil
}

// ── NASA ─────────────────────────────────────────────────────────────────

type APOD struct {
	Date        string `json:"date"`
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	MediaType   string `json:"media_type"`
	URL         string `json:"url"`
	HDURL       string `json:"hdurl,omitempty"`
	Thumbnail   string `json:"thumbnail_url,omitempty"`
	Copyright   string `json:"copyright,omitempty"`
}

// APOD returns the Astronomy Picture of the Day for date (YYYY-MM-DD, empty =
// latest).
//
// In Sept 2026 APOD moved from apod.nasa.gov to science.nasa.gov/apod, and
// api.nasa.gov's APOD endpoint has been returning HTTP 500 since. So:
//  1. try api.nasa.gov (in case it recovers),
//  2. new pictures (from 2026-09-30): science.nasa.gov's APOD RSS feed,
//  3. older pictures: the frozen classic archive at apod.nasa.gov/apod/apYYMMDD.html.
func (c *Client) APOD(ctx context.Context, date string) (*APOD, error) {
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, errors.New("date must be YYYY-MM-DD")
		}
	}
	ttl := 24 * time.Hour
	if date == "" {
		ttl = 30 * time.Minute
	}
	return cached(c, "apod:"+date, ttl, func() (*APOD, error) {
		if date != "" {
			return c.apodDay(ctx, date)
		}
		if a, err := c.apodAPI(ctx, ETToday()); err == nil {
			return a, nil
		}
		items, err := c.apodFeedPage(ctx, 1)
		if err != nil {
			return nil, fmt.Errorf("NASA APOD unavailable: %w", err)
		}
		if len(items) == 0 {
			return nil, errors.New("NASA APOD feed is empty")
		}
		return &items[0], nil
	})
}

// apodNewSite is the first day published only on science.nasa.gov.
const apodNewSite = "2026-09-30"

func (c *Client) apodDay(ctx context.Context, date string) (*APOD, error) {
	if a, err := c.apodAPI(ctx, date); err == nil {
		return a, nil
	}
	if date >= apodNewSite {
		for page := 1; page <= 12; page++ { // 6 per page → ~10 weeks back
			items, err := c.apodFeedPage(ctx, page)
			if err != nil {
				return nil, fmt.Errorf("NASA APOD feed: %w", err)
			}
			if len(items) == 0 {
				break
			}
			for i := range items {
				if items[i].Date == date {
					return &items[i], nil
				}
			}
			if items[len(items)-1].Date < date {
				break // went past it — no picture that day
			}
		}
		return nil, fmt.Errorf("NASA has no picture for %s (yet)", date)
	}
	return c.apodClassic(ctx, date)
}

// apodAPI asks api.nasa.gov (fails fast; it is often down).
func (c *Client) apodAPI(ctx context.Context, date string) (*APOD, error) {
	q := url.Values{"api_key": {c.cfg.NASAKey}, "date": {date}, "thumbs": {"true"}}
	var a APOD
	if err := c.get(ctx, "https://api.nasa.gov/planetary/apod?"+q.Encode(), nil, &a); err != nil {
		return nil, err
	}
	if a.Title == "" || a.URL == "" {
		return nil, errors.New("api.nasa.gov: empty APOD")
	}
	a.Copyright = strings.TrimSpace(strings.ReplaceAll(a.Copyright, "\n", " "))
	return &a, nil
}

// ── science.nasa.gov APOD RSS ──

var reSlugDate = regexp.MustCompile(`apod-(\d{4})-([a-z]+)-(\d{1,2})(?:-|/|$)`)

func (c *Client) apodFeedPage(ctx context.Context, page int) ([]APOD, error) {
	return cached(c, fmt.Sprintf("apodfeed:%d", page), time.Hour, func() ([]APOD, error) {
		u := "https://science.nasa.gov/feed/apod-basic/"
		if page > 1 {
			u += fmt.Sprintf("?paged=%d", page)
		}
		var body []byte
		if err := c.get(ctx, u, map[string]string{"Accept": "application/rss+xml, application/xml"}, &body); err != nil {
			if page > 1 && strings.Contains(err.Error(), "HTTP 404") {
				return []APOD{}, nil // past the last page
			}
			return nil, err
		}
		var rss struct {
			Items []struct {
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				PubDate     string `xml:"pubDate"`
				HDURL       string `xml:"hdurl"`
				Credit      string `xml:"credit"`
				Copyright   string `xml:"copyright"`
				Explanation string `xml:"explanation"`
				Description string `xml:"description"`
				Encoded     string `xml:"encoded"`
			} `xml:"channel>item"`
		}
		if err := xml.Unmarshal(body, &rss); err != nil {
			return nil, fmt.Errorf("APOD feed: %w", err)
		}
		out := []APOD{}
		for _, it := range rss.Items {
			a := APOD{Title: cleanHTML(it.Title), MediaType: "image", Copyright: cleanHTML(firstNonEmpty(it.Copyright, it.Credit))}
			a.Explanation = cleanHTML(firstNonEmpty(it.Explanation, it.Description))
			a.Date = slugDate(it.Link)
			if a.Date == "" {
				if t, err := time.Parse(time.RFC1123Z, it.PubDate); err == nil {
					a.Date = t.In(usEastern()).Format("2006-01-02")
				}
			}
			img := it.HDURL
			if img == "" {
				if m := reIMG.FindStringSubmatch(it.Encoded); m != nil {
					img = html.UnescapeString(m[1])
				}
			}
			if m := reIFRAME.FindStringSubmatch(it.Encoded); m != nil && img == "" {
				a.MediaType, a.URL = "video", html.UnescapeString(m[1])
			} else if img != "" {
				a.HDURL = html.UnescapeString(img)
				a.URL = sizedAsset(a.HDURL, 1600)
				a.Thumbnail = sizedAsset(a.HDURL, 320)
			} else {
				a.MediaType, a.URL = "other", it.Link
			}
			if a.Title != "" && a.Date != "" {
				out = append(out, a)
			}
		}
		return out, nil
	})
}

var months = map[string]time.Month{"january": 1, "february": 2, "march": 3, "april": 4, "may": 5, "june": 6, "july": 7, "august": 8, "september": 9, "october": 10, "november": 11, "december": 12}

func slugDate(link string) string {
	m := reSlugDate.FindStringSubmatch(strings.ToLower(link))
	if m == nil {
		return ""
	}
	mon, ok := months[m[2]]
	if !ok {
		return ""
	}
	var y, d int
	fmt.Sscan(m[1], &y)
	fmt.Sscan(m[3], &d)
	return time.Date(y, mon, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// sizedAsset sets the width of a science.nasa.gov "dynamicimage" URL.
func sizedAsset(u string, w int) string {
	p, err := url.Parse(u)
	if err != nil || !strings.Contains(p.Path, "/dynamicimage/") {
		return u
	}
	q := p.Query()
	q.Set("w", fmt.Sprint(w))
	q.Set("h", fmt.Sprint(w))
	q.Set("fit", "clip")
	q.Del("crop")
	p.RawQuery = q.Encode()
	return p.String()
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// ── classic archive (up to 2026-09-29) ──

var (
	reIMG     = regexp.MustCompile(`(?is)<img[^>]+src="([^"]+)"`)
	reHREF    = regexp.MustCompile(`(?is)<a\s+href="(image/[^"]+)"`)
	reIFRAME  = regexp.MustCompile(`(?is)<iframe[^>]+src="([^"]+)"`)
	reTITLE   = regexp.MustCompile(`(?is)</center>\s*<center>\s*<b>(.*?)</b>`)
	reCREDIT  = regexp.MustCompile(`(?is)<b>[^<]*Credit.*?</b>(.*?)</center>`)
	reEXPLAIN = regexp.MustCompile(`(?is)Explanation:\s*</b>(.*?)<p>\s*<center>`)
	reTAGS    = regexp.MustCompile(`(?s)<[^>]+>`)
	reSPACE   = regexp.MustCompile(`\s+`)
	rePUNCT   = regexp.MustCompile(`\s+([.,;:!?])`)
)

var reBLOCK = regexp.MustCompile(`(?i)<(br|/?p|/?div|/?li|/?h\d)[^>]*>`)

func cleanHTML(s string) string {
	s = reBLOCK.ReplaceAllString(s, " ")
	s = reTAGS.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(rePUNCT.ReplaceAllString(reSPACE.ReplaceAllString(s, " "), "$1"))
}

// apodClassic reads https://apod.nasa.gov/apod/apYYMMDD.html (no key needed).
func (c *Client) apodClassic(ctx context.Context, date string) (*APOD, error) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil, err
	}
	page := "https://apod.nasa.gov/apod/ap" + d.Format("060102") + ".html"
	var body []byte
	if err := c.get(ctx, page, map[string]string{"Accept": "text/html"}, &body); err != nil {
		return nil, err
	}
	doc := string(body)
	if !strings.Contains(doc, "Explanation") {
		return nil, fmt.Errorf("no classic APOD page for %s", date)
	}
	abs := func(u string) string {
		if strings.HasPrefix(u, "http") {
			return u
		}
		if strings.HasPrefix(u, "//") {
			return "https:" + u
		}
		return "https://apod.nasa.gov/apod/" + strings.TrimPrefix(u, "/")
	}
	a := &APOD{Date: date, MediaType: "image"}
	if m := reIFRAME.FindStringSubmatch(doc); m != nil {
		a.MediaType, a.URL = "video", abs(m[1])
	} else if h := reHREF.FindStringSubmatch(doc); h != nil {
		a.HDURL = abs(h[1])
		a.URL = a.HDURL
		for _, m := range reIMG.FindAllStringSubmatch(doc, -1) {
			if strings.HasPrefix(m[1], "image/") { // the day's picture, not a logo
				a.URL = abs(m[1])
				break
			}
		}
	} else {
		a.MediaType, a.URL = "other", page
	}
	if m := reTITLE.FindStringSubmatch(doc); m != nil {
		a.Title = cleanHTML(m[1])
	}
	if m := reCREDIT.FindStringSubmatch(doc); m != nil {
		a.Copyright = cleanHTML(m[1])
	}
	if m := reEXPLAIN.FindStringSubmatch(doc); m != nil {
		a.Explanation = cleanHTML(m[1])
	}
	if a.Title == "" {
		return nil, errors.New("apod.nasa.gov: could not read the page")
	}
	return a, nil
}

// ETToday is today's date in US Eastern time — APOD's calendar.
func ETToday() string { return time.Now().In(usEastern()).Format("2006-01-02") }

func usEastern() *time.Location {
	if loc, err := time.LoadLocation("America/New_York"); err == nil {
		return loc
	}
	return time.FixedZone("ET", -5*3600)
}

// APODRange returns the pictures between two dates (max 31 days), newest first.
func (c *Client) APODRange(ctx context.Context, start, end string) ([]APOD, error) {
	s, err1 := time.Parse("2006-01-02", start)
	e, err2 := time.Parse("2006-01-02", end)
	if err1 != nil || err2 != nil || e.Before(s) || e.Sub(s) > 31*24*time.Hour {
		return nil, errors.New("give start and end as YYYY-MM-DD, at most 31 days apart")
	}
	return cached(c, "apods:"+start+":"+end, time.Hour, func() ([]APOD, error) {
		q := url.Values{"api_key": {c.cfg.NASAKey}, "thumbs": {"true"}, "start_date": {start}, "end_date": {end}}
		var list []APOD
		if err := c.get(ctx, "https://api.nasa.gov/planetary/apod?"+q.Encode(), nil, &list); err == nil && len(list) > 0 {
			sort.Slice(list, func(i, j int) bool { return list[i].Date > list[j].Date })
			return list, nil
		}
		seen := map[string]bool{}
		list = nil
		// New-site days from the feed.
		if end >= apodNewSite {
			for page := 1; page <= 8; page++ {
				items, err := c.apodFeedPage(ctx, page)
				if err != nil || len(items) == 0 {
					break
				}
				for _, a := range items {
					if a.Date >= start && a.Date <= end && !seen[a.Date] {
						seen[a.Date] = true
						list = append(list, a)
					}
				}
				if items[len(items)-1].Date <= start {
					break
				}
			}
		}
		// Older days from the classic archive, a few at a time.
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for d := s; !d.After(e); d = d.AddDate(0, 0, 1) {
			day := d.Format("2006-01-02")
			if day >= apodNewSite || seen[day] {
				continue
			}
			wg.Add(1)
			go func(day string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if a, err := c.APOD(ctx, day); err == nil {
					mu.Lock()
					list = append(list, *a)
					mu.Unlock()
				}
			}(day)
		}
		wg.Wait()
		if len(list) == 0 {
			return nil, errors.New("NASA APOD is unavailable right now")
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Date > list[j].Date })
		return list, nil
	})
}

type Asteroid struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Hazardous   bool    `json:"hazardous"`
	DiameterMin float64 `json:"diameter_min_m"`
	DiameterMax float64 `json:"diameter_max_m"`
	Approach    string  `json:"approach"` // close-approach time (UTC text)
	ApproachTS  int64   `json:"approach_ts"`
	MissKm      float64 `json:"miss_km"`
	MissLunar   float64 `json:"miss_lunar"`
	SpeedKmh    float64 `json:"speed_kmh"`
	Magnitude   float64 `json:"magnitude"`
}

// Asteroids returns near-Earth objects passing in the 7 days from start.
func (c *Client) Asteroids(ctx context.Context, start time.Time) ([]Asteroid, error) {
	s := start.UTC().Format("2006-01-02")
	e := start.UTC().AddDate(0, 0, 6).Format("2006-01-02")
	return cached(c, "neo:"+s, 3*time.Hour, func() ([]Asteroid, error) {
		var feed struct {
			Objects map[string][]struct {
				ID        string  `json:"id"`
				Name      string  `json:"name"`
				URL       string  `json:"nasa_jpl_url"`
				Magnitude float64 `json:"absolute_magnitude_h"`
				Hazard    bool    `json:"is_potentially_hazardous_asteroid"`
				Diameter  struct {
					Meters struct {
						Min float64 `json:"estimated_diameter_min"`
						Max float64 `json:"estimated_diameter_max"`
					} `json:"meters"`
				} `json:"estimated_diameter"`
				Approaches []struct {
					Full  string `json:"close_approach_date_full"`
					Epoch int64  `json:"epoch_date_close_approach"`
					Speed struct {
						Kmh string `json:"kilometers_per_hour"`
					} `json:"relative_velocity"`
					Miss struct {
						Km    string `json:"kilometers"`
						Lunar string `json:"lunar"`
					} `json:"miss_distance"`
					Body string `json:"orbiting_body"`
				} `json:"close_approach_data"`
			} `json:"near_earth_objects"`
		}
		q := url.Values{"api_key": {c.cfg.NASAKey}, "start_date": {s}, "end_date": {e}}
		if err := c.get(ctx, "https://api.nasa.gov/neo/rest/v1/feed?"+q.Encode(), nil, &feed); err != nil {
			time.Sleep(800 * time.Millisecond) // NASA's gateway often 500s once, then works
			if err2 := c.get(ctx, "https://api.nasa.gov/neo/rest/v1/feed?"+q.Encode(), nil, &feed); err2 != nil {
				return nil, err
			}
		}
		out := []Asteroid{}
		for _, day := range feed.Objects {
			for _, o := range day {
				a := Asteroid{ID: o.ID, Name: strings.Trim(o.Name, "() "), URL: o.URL, Hazardous: o.Hazard, Magnitude: o.Magnitude,
					DiameterMin: o.Diameter.Meters.Min, DiameterMax: o.Diameter.Meters.Max}
				if len(o.Approaches) > 0 {
					ap := o.Approaches[0]
					a.Approach, a.ApproachTS = ap.Full, ap.Epoch
					a.MissKm, a.MissLunar, a.SpeedKmh = num(ap.Miss.Km), num(ap.Miss.Lunar), num(ap.Speed.Kmh)
				}
				out = append(out, a)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ApproachTS < out[j].ApproachTS })
		return out, nil
	})
}

type EarthImage struct {
	Image   string  `json:"image"`
	Caption string  `json:"caption"`
	Date    string  `json:"date"`
	URL     string  `json:"url"` // full PNG
	Thumb   string  `json:"thumb"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

// Earth returns NASA EPIC's latest full-disc photos of Earth (DSCOVR satellite).
// EPIC's own site needs no key, so the image URLs can be used directly.
func (c *Client) Earth(ctx context.Context) ([]EarthImage, error) {
	return cached(c, "epic", time.Hour, func() ([]EarthImage, error) {
		var list []struct {
			Image    string `json:"image"`
			Caption  string `json:"caption"`
			Date     string `json:"date"`
			Centroid struct {
				Lat float64 `json:"lat"`
				Lon float64 `json:"lon"`
			} `json:"centroid_coordinates"`
		}
		if err := c.get(ctx, "https://epic.gsfc.nasa.gov/api/natural", nil, &list); err != nil {
			// Same data through api.nasa.gov (uses the key).
			if err2 := c.get(ctx, "https://api.nasa.gov/EPIC/api/natural?api_key="+url.QueryEscape(c.cfg.NASAKey), nil, &list); err2 != nil {
				return nil, err
			}
		}
		out := []EarthImage{}
		for _, it := range list {
			t, err := time.Parse("2006-01-02 15:04:05", it.Date)
			if err != nil {
				continue
			}
			p := t.Format("2006/01/02")
			out = append(out, EarthImage{Image: it.Image, Caption: it.Caption, Date: it.Date, Lat: it.Centroid.Lat, Lon: it.Centroid.Lon,
				URL:   "https://epic.gsfc.nasa.gov/archive/natural/" + p + "/png/" + it.Image + ".png",
				Thumb: "https://epic.gsfc.nasa.gov/archive/natural/" + p + "/thumbs/" + it.Image + ".jpg"})
		}
		return out, nil
	})
}

// ── small JSON helpers ───────────────────────────────────────────────────

func dig(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		var f float64
		fmt.Sscan(strings.TrimSpace(x), &f)
		return f
	case map[string]any: // e.g. {"value": 123, "year": 2024}
		for _, k := range []string{"value", "total", "count"} {
			if f := num(x[k]); f != 0 {
				return f
			}
		}
	}
	return 0
}

func list(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := str(m[k]); s != "" {
			return s
		}
		// nested {"name": {"common": ...}} or {"name": {"en": ...}}
		if mm, ok := m[k].(map[string]any); ok {
			for _, kk := range []string{"common", "english", "en", "eng"} {
				if s := str(mm[kk]); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func anyStr(m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if s := str(m[k]); len(s) > 3 && !strings.Contains(k, "code") && !strings.Contains(k, "iso") && !strings.Contains(k, "tag") {
			return s
		}
	}
	return ""
}

// latLng reads {"lat","lng"}, {"latitude","longitude"} or [lat, lng].
func latLng(v any) (float64, float64) {
	switch x := v.(type) {
	case map[string]any:
		lat := num(x["lat"])
		if lat == 0 {
			lat = num(x["latitude"])
		}
		lng := num(x["lng"])
		if lng == 0 {
			lng = num(x["lon"])
		}
		if lng == 0 {
			lng = num(x["longitude"])
		}
		return lat, lng
	case []any:
		if len(x) >= 2 {
			return num(x[0]), num(x[1])
		}
	}
	return 0, 0
}
