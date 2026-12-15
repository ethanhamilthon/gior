package giorlib

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestModelDiscovery(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Title") != "Gior" {
			t.Error("missing custom header")
		}
		fmt.Fprint(w, `{"data":[{"id":"x"},{"id":"z"}]}`)
	}))
	defer s.Close()
	r, err := Open(Options{Database: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := CallContext{Runtime: r, Context: context.Background()}
	call := func(name string, a ...any) {
		_, e := api(c, name, a)
		if e != nil {
			t.Fatal(e)
		}
	}
	call("provider.create", object{"name": "a", "protocol": "chat", "url": s.URL, "headers": object{"X-Title": "Gior"}, "models": object{"x": object{"context": int64(400000), "name": "X", "price": object{"input": 1.25}}, "y": object{}}})
	check := func(n int, fail bool) {
		v, errs, e := r.Models(c.Context, "a")
		if e != nil || len(v) != n || obj(v[0])["name"] != "X" || (errs["a"] != nil) != fail {
			t.Fatal(v, errs, e)
		}
	}
	check(3, false)
	s.Close()
	check(2, true)
	call("provider.update", object{"name": "a", "discover": false})
	check(2, false)
}
