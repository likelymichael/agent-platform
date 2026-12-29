package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(url string) func(string) string {
	return func(k string) string {
		return map[string]string{"LITELLM_MASTER_KEY": "sk-master", "GATEWAY_URL": url}[k]
	}
}

func createArgs(path string) []string {
	return []string{"key", "create", "--name", "app", "--models", "scoring, drafting", "--budget", "5", "--period", "1d", "--out", path}
}

func TestKeyCreateSavesKeyWithoutPrintingIt(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Write([]byte(`{"key":"sk-secret"}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "keys", "app")
	var out bytes.Buffer
	if err := run(context.Background(), createArgs(path), env(srv.URL), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "sk-secret") {
		t.Error("output contains the key")
	}
	if b, _ := os.ReadFile(path); string(b) != "sk-secret\n" {
		t.Errorf("file = %q", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}

	// A second run must not overwrite the saved key or create another one.
	if err := run(context.Background(), createArgs(path), env(srv.URL), &out); err == nil || calls != 1 {
		t.Errorf("second run: err = %v, calls = %d", err, calls)
	}
}

func TestKeyCreateRemovesFileOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"alias exists"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "app")
	err := run(context.Background(), createArgs(path), env(srv.URL), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), srv.URL+" returned 400: alias exists") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("empty key file left behind: %v", err)
	}
}

func TestInvalidArguments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request sent for invalid arguments")
	}))
	defer srv.Close()
	for name, args := range map[string]string{
		"path in name":    "key create --name ../x --models scoring --budget 1 --period 1d",
		"no models":       "key create --name x --models , --budget 1 --period 1d",
		"zero budget":     "key create --name x --models scoring --budget 0 --period 1d",
		"NaN budget":      "key create --name x --models scoring --budget NaN --period 1d",
		"no period":       "key create --name x --models scoring --budget 1",
		"extra argument":  "spend --key-name x y",
		"no key name":     "spend",
		"unknown command": "key delete",
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(context.Background(), strings.Fields(args), env(srv.URL), &bytes.Buffer{}); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestSpend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"keys":[{"key_alias":"app","models":["scoring"],"spend":0.25,"total_spend":1.5,"max_budget":5,"budget_duration":"1d"}]}`))
	}))
	defer srv.Close()
	var out bytes.Buffer
	if err := run(context.Background(), []string{"spend", "--key-name", "app"}, env(srv.URL), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "$0.250000 of $5 per 1d") {
		t.Errorf("output:\n%s", out.String())
	}
}
