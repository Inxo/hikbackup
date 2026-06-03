package main

import (
	"bytes"
	"crypto/md5"
	"crypto/tls"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// digestClient performs HTTP requests with Digest (or Basic) authentication.
// It transparently handles the 401 challenge/response cycle.
type digestClient struct {
	username string
	password string
	http     *http.Client
}

func newDigestClient(username, password string, skipTLS bool) *digestClient {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: skipTLS}, //nolint:gosec
	}
	return &digestClient{
		username: username,
		password: password,
		http: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
		},
	}
}

// newDownloadClient returns a client with no timeout, for large file downloads.
func newDownloadClient(username, password string, skipTLS bool) *digestClient {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: skipTLS}, //nolint:gosec
	}
	return &digestClient{
		username: username,
		password: password,
		http:     &http.Client{Transport: transport},
	}
}

func (c *digestClient) Get(rawURL string) (*http.Response, error) {
	return c.do("GET", rawURL, nil)
}

func (c *digestClient) Post(rawURL string, body []byte) (*http.Response, error) {
	return c.do("POST", rawURL, body)
}

func (c *digestClient) do(method, rawURL string, body []byte) (*http.Response, error) {
	makeReq := func(authHeader string) (*http.Request, error) {
		var br io.Reader
		if len(body) > 0 {
			br = bytes.NewReader(body)
		}
		req, err := http.NewRequest(method, rawURL, br)
		if err != nil {
			return nil, err
		}
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/xml; charset=UTF-8")
		}
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		return req, nil
	}

	// First attempt — no auth.
	req, err := makeReq("")
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	resp.Body.Close()

	wwwAuth := resp.Header.Get("WWW-Authenticate")

	var authHeader string
	if strings.HasPrefix(wwwAuth, "Digest ") {
		authHeader = c.buildDigestHeader(wwwAuth, method, rawURL)
	} else {
		// Fallback: Basic auth.
		req2, mkErr := makeReq("")
		if mkErr != nil {
			return nil, mkErr
		}
		req2.SetBasicAuth(c.username, c.password)
		return c.http.Do(req2)
	}

	req2, err := makeReq(authHeader)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req2)
}

func (c *digestClient) buildDigestHeader(wwwAuth, method, rawURL string) string {
	params := parseHeaderKV(wwwAuth[len("Digest "):])
	realm := params["realm"]
	nonce := params["nonce"]
	qop := params["qop"]

	u, _ := url.Parse(rawURL)
	uri := u.RequestURI()

	nc := "00000001"
	cnonce := fmt.Sprintf("%08x", rand.Uint32()) //nolint:gosec

	ha1 := hexMD5(c.username + ":" + realm + ":" + c.password)
	ha2 := hexMD5(method + ":" + uri)

	var responseHash string
	if strings.Contains(qop, "auth") {
		responseHash = hexMD5(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":auth:" + ha2)
	} else {
		responseHash = hexMD5(ha1 + ":" + nonce + ":" + ha2)
	}

	h := fmt.Sprintf(
		`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`,
		c.username, realm, nonce, uri, responseHash,
	)
	if strings.Contains(qop, "auth") {
		h += fmt.Sprintf(`, qop=auth, nc=%s, cnonce="%s"`, nc, cnonce)
	}
	if algo, ok := params["algorithm"]; ok {
		h += fmt.Sprintf(`, algorithm=%s`, algo)
	}
	return h
}

func hexMD5(s string) string {
	sum := md5.Sum([]byte(s))
	return fmt.Sprintf("%x", sum)
}

// parseHeaderKV parses a comma-separated key="value" string from an HTTP header.
func parseHeaderKV(s string) map[string]string {
	m := make(map[string]string)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		i := strings.Index(part, "=")
		if i < 0 {
			continue
		}
		k := strings.TrimSpace(part[:i])
		v := strings.Trim(strings.TrimSpace(part[i+1:]), `"`)
		m[k] = v
	}
	return m
}
