package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"
)

// The production host filter expects APP_URL even on loopback probes.
func probe() error {
	u, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid APP_URL")
	}
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8000/up", nil)
	if err != nil {
		return err
	}
	req.Host = u.Host
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("readiness check: %s", resp.Status)
	}
	return nil
}
