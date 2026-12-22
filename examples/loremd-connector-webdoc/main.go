// Command loremd-connector-webdoc is an example loremd connector, built the way
// a third party would: its own module, importing nothing from loremd. It pulls
// one text page from a docs server.
//
//	WEBDOC_URL    the docs server, for example https://docs.example.com
//	WEBDOC_TOKEN  optional bearer token
//
// The target is a page's path on that server. The server comes from the
// environment, not the target, because a target can arrive from a teammate's
// push and must never decide where the token is sent.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
)

type request struct {
	Message    string `json:"message"`
	Target     string `json:"target"`
	PullRecord record `json:"pull_record"`
	Dir        string `json:"dir"`
}

// record is this connector's pull record. loremd stores it without reading it.
type record struct {
	ETag string `json:"etag"`
}

type object = map[string]any

func main() {
	var req request
	err := json.NewDecoder(os.Stdin).Decode(&req)
	var answer object
	if err == nil {
		answer, err = handle(req)
	}
	if err != nil {
		answer = object{"error": err.Error()}
	}
	json.NewEncoder(os.Stdout).Encode(answer)
}

func handle(req request) (object, error) {
	if req.Message == "describe" {
		return object{"protocol": 1, "kind": "webdoc", "summary": "A page's path on the docs server at $WEBDOC_URL"}, nil
	}
	name := path.Base(path.Clean("/" + req.Target))
	if name == "/" {
		return nil, errors.New("the target must be a page's path, like guide/setup.md")
	}
	switch req.Message {
	case "preview":
		if _, _, err := get(req.Target, ""); err != nil {
			return nil, err
		}
		return object{"title": name[:len(name)-len(path.Ext(name))], "files": []string{name}}, nil
	case "pull":
		body, etag, err := get(req.Target, req.PullRecord.ETag)
		if err != nil {
			return nil, err
		}
		if body == nil { // unchanged
			return object{"pull_record": req.PullRecord}, nil
		}
		if err := os.WriteFile(filepath.Join(req.Dir, name), body, 0o644); err != nil {
			return nil, err
		}
		return object{"complete": true, "pull_record": record{etag}}, nil
	}
	return nil, fmt.Errorf("unknown message %q", req.Message)
}

// get fetches a page, or returns a nil body when it still has the given ETag.
func get(target, etag string) ([]byte, string, error) {
	base := os.Getenv("WEBDOC_URL")
	if base == "" {
		return nil, "", errors.New("set WEBDOC_URL to the docs server")
	}
	u, err := url.JoinPath(base, target)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, "", err
	}
	if token := os.Getenv("WEBDOC_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, nil
	case http.StatusOK:
		body, err := io.ReadAll(resp.Body)
		return body, resp.Header.Get("ETag"), err
	}
	return nil, "", fmt.Errorf("%s answered %s", u, resp.Status)
}
