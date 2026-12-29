package litellm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "sk-master")
}

func TestCreateKey(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/key/generate" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-master" {
			t.Errorf("Authorization = %q", got)
		}
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		want := map[string]any{
			"key_alias":       "job-pipeline",
			"models":          []any{"scoring", "drafting"},
			"max_budget":      5.0,
			"budget_duration": "1d",
			"key_type":        "llm_api",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("body = %v, want %v", got, want)
		}
		w.Write([]byte(`{"key":"sk-new"}`))
	})
	key, err := c.CreateKey(context.Background(), KeyRequest{
		Name: "job-pipeline", Models: []string{"scoring", "drafting"}, Budget: 5, Period: "1d",
	})
	if err != nil || key != "sk-new" {
		t.Fatalf("CreateKey = %q, %v", key, err)
	}
}

func TestCreateKeyRejectsEmptyModels(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("request sent; an empty list would grant every model")
	})
	if _, err := c.CreateKey(context.Background(), KeyRequest{Name: "x", Budget: 1, Period: "1d"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestAPIErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status     int
		body, want string
	}{
		"litellm shape": {400, `{"error":{"message":"alias exists","code":"400"}}`, "alias exists"},
		"plain text":    {502, "bad gateway\n", "bad gateway"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			_, err := c.CreateKey(context.Background(), KeyRequest{Name: "x", Models: []string{"scoring"}})
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != tc.status || apiErr.Message != tc.want {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestSpendByName(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/key/list" || q.Get("return_full_object") != "true" {
			t.Errorf("got %s", r.URL)
		}
		if q.Get("key_alias") != "job-pipeline" {
			w.Write([]byte(`{"keys":[]}`))
			return
		}
		w.Write([]byte(`{"keys":[
			{"key_alias":"job-pipeline-2","spend":9},
			{"key_alias":"job-pipeline","models":["scoring"],"spend":0.25,"total_spend":1.5,
			 "max_budget":5,"budget_duration":"1d","budget_reset_at":"2027-01-02T00:00:00Z"}]}`))
	})
	got, err := c.SpendByName(context.Background(), "job-pipeline")
	if err != nil {
		t.Fatal(err)
	}
	if got.Spend != 0.25 || got.TotalSpend != 1.5 || got.MaxBudget == nil || *got.MaxBudget != 5 || got.BudgetResetAt == nil {
		t.Errorf("got %+v", got)
	}
	if _, err := c.SpendByName(context.Background(), "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("err = %v, want ErrKeyNotFound", err)
	}
}
