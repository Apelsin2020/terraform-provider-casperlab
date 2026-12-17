package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestRenewalLifecycle(t *testing.T) {
	enabled := true
	writes := 0
	a := mock(t, func(r *http.Request) (int, string) {
		if r.URL.Path != "/api/services/42" {
			t.Fatal(r.URL)
		}
		switch r.Method {
		case "GET":
		case "PUT":
			var body map[string]bool
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 {
				t.Fatal("invalid request")
			}
			var ok bool
			enabled, ok = body["auto_renew"]
			if !ok {
				t.Fatal("missing auto_renew")
			}
			writes++
		default:
			t.Fatal("must not cancel a service")
		}
		return 200, fmt.Sprintf(`{"id":42,"auto_renew":%t}`, enabled)
	})
	ctx := context.Background()
	r := renewResource()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"service_id": 42, "enabled": false})
	if r.CreateContext(ctx, d, a).HasError() || enabled || d.Id() != "42" {
		t.Fatal("create")
	}
	if r.UpdateContext(ctx, d, a).HasError() || writes != 1 {
		t.Fatal("redundant update")
	}
	enabled = true
	if r.ReadContext(ctx, d, a).HasError() || !d.Get("enabled").(bool) {
		t.Fatal("refresh")
	}
	if r.DeleteContext(ctx, d, a).HasError() || d.Id() != "" || !enabled || writes != 1 {
		t.Fatal("detach")
	}
}
