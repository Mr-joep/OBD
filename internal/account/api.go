// Package account connects the program with an account on the website: logging
// in, cars with their history and settings, and sending scans. Without an
// account or without internet, the rest of the program works the same. What is
// sent is described in docs/api.md of the website.
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"canmon/internal/about"
)

var (
	ErrLogin   = errors.New("log in again: this device is no longer logged in")
	ErrOffline = errors.New("the website cannot be reached; everything else keeps working")
	ErrRefused = errors.New("you refused this device on the website")
	ErrExpired = errors.New("the code is too old; press Log in again")
	errPending = errors.New("not approved yet")
)

// maxReply limits what is read from the website.
const maxReply = 16 << 20

type client struct {
	server string // without a slash at the end
	http   *http.Client
}

func newClient(server string) *client {
	return &client{server, &http.Client{
		// The token must never travel to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// call sends one request. in is sent as JSON, unless it is a []byte with a scan.
func (c *client) call(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	kind, wait := "application/json", 20*time.Second
	switch v := in.(type) {
	case nil:
	case []byte:
		body, kind, wait = bytes.NewReader(v), "application/gzip", 5*time.Minute
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	ctx, stop := context.WithTimeout(ctx, wait)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, method, c.server+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "CAN-Monitor/"+about.Version)
	if body != nil {
		req.Header.Set("Content-Type", kind)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return context.Canceled
		}
		return ErrOffline
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return ErrOffline
	}
	if res.StatusCode/100 == 2 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("the website gave an answer that the app does not understand")
		}
		return nil
	}
	var e struct{ Error, Message string }
	json.Unmarshal(b, &e)
	switch {
	case e.Error == "login":
		return ErrLogin
	case e.Error == "pending":
		return errPending
	case e.Error == "denied":
		return ErrRefused
	case e.Error == "expired":
		return ErrExpired
	case e.Message != "":
		return &Problem{e.Error, e.Message}
	}
	return fmt.Errorf("the website gave an error (%d); try again later", res.StatusCode)
}

// Problem is an error with a text of the website.
type Problem struct{ Code, Message string }

func (p *Problem) Error() string { return p.Message }

func query(key, value string) string { return "?" + url.Values{key: {value}}.Encode() }
