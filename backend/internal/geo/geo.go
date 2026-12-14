package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Location holds auto-detected geographical metadata for a server IP.
type Location struct {
	Country string  `json:"country"`
	City    string  `json:"city"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Region  string  `json:"region"`
}

type ipAPIResponse struct {
	Status  string  `json:"status"`
	Country string  `json:"country"`
	City    string  `json:"city"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

var (
	cache   = map[string]Location{}
	cacheMu sync.Mutex
)

// ExtractHost extracts the hostname/IP from a bare IP, host:port, or URL (http:// / ssh://).
func ExtractHost(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "://"); idx != -1 {
		s = s[idx+3:]
	}
	if at := strings.Index(s, "@"); at != -1 {
		s = s[at+1:]
	}
	if slash := strings.Index(s, "/"); slash != -1 {
		s = s[:slash]
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}
	return s
}

// LookupIP auto-detects city, country, and coordinates using ip-api.com (matching Mission 1).
// For private/loopback IPs, queries ip-api.com for the caller's public location, falling back to "local".
func LookupIP(ctx context.Context, rawHostOrIP string) Location {
	host := ExtractHost(rawHostOrIP)
	parsed := net.ParseIP(host)

	cacheKey := host
	apiURL := "http://ip-api.com/json/" + host + "?fields=status,country,city,lat,lon"
	if host == "" || (parsed != nil && (parsed.IsLoopback() || parsed.IsPrivate())) {
		cacheKey = "self"
		apiURL = "http://ip-api.com/json/?fields=status,country,city,lat,lon"
	}

	cacheMu.Lock()
	if cached, ok := cache[cacheKey]; ok {
		cacheMu.Unlock()
		return cached
	}
	cacheMu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Location{Region: "auto"}
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Location{Region: "local"}
	}
	defer resp.Body.Close()

	var body ipAPIResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Status != "success" {
		return Location{Region: "local"}
	}

	region := strings.TrimSpace(fmt.Sprintf("%s, %s", body.City, body.Country))
	if region == "," || region == "" {
		region = "auto"
	}
	loc := Location{
		Country: body.Country,
		City:    body.City,
		Lat:     body.Lat,
		Lon:     body.Lon,
		Region:  region,
	}

	cacheMu.Lock()
	cache[cacheKey] = loc
	cacheMu.Unlock()

	return loc
}

