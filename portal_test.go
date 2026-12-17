package main

import (
	"context"
	"encoding/json"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"net/http"
	"reflect"
	"testing"
)

func TestPortal(t *testing.T) {
	for _, tc := range []struct {
		name, read, reply, write, body string
		remove                         bool
	}{
		{"domain_lock", "domains/7", `{"security":{"locked":false}}`, "PUT domains/7/lock", `{"locked":false}`, false},
		{"domain_privacy", "domains/7", `{"security":{"privacy":true}}`, "PUT domains/7/privacy", `{"enabled":true}`, false},
		{"domain_nameservers", "domains/7", `{"nameservers":["a.test","b.test"]}`, "PUT domains/7/nameservers", `{"nameservers":["a.test","b.test"]}`, false},
		{"domain_contact", "domains/7", `{"domain_contact_id":1}`, "PUT domains/7/contact", `{"domain_contact_id":3}`, false},
		{"domain_dnssec", "domains/7/dnssec", `{"mode":"own","dnssec":{"status":"enabled","records":["auto"]}}`, "POST domains/7/dnssec", `{"enabled":true}`, false},
		{"domain_hosting", "domains/7/hosting", `{"current":3}`, "POST domains/7/hosting", `{"service_id":3}`, true},
		{"domain_forward", "domains/7/forwarding", `{"redirect":{"target_url":"https://example.org/","code":302}}`, "PUT domains/7/forward", `{"target_url":"https://example.org/","code":302}`, true},
		{"domain_mail_forwards", "domains/7/forwarding", `{"mail":[{"id":2,"alias":"info","targets":["test@example.org"]}]}`, "PUT domains/7/mail-forwards", `{"aliases":[{"alias":"info","targets":["test@example.org"]}]}`, true},
		{"service_monitor", "services/7/monitor", `{"monitor":{"url":"https://example.org/","keyword":null,"paused":false,"interval_minutes":5}}`, "PUT services/7/monitor", `{"url":"https://example.org/","keyword":"","paused":false,"interval_minutes":5}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := provider().ResourcesMap["casperlab_"+tc.name]
			var args, want map[string]any
			json.Unmarshal([]byte(tc.body), &args)
			json.Unmarshal([]byte(tc.body), &want)
			for k, v := range args {
				if n, ok := v.(float64); ok {
					args[k] = int(n)
				}
			}
			if tc.name == "service_monitor" {
				args["service_id"] = 7
			} else {
				args["domain_id"] = 7
			}
			d := schema.TestResourceDataRaw(t, r.Schema, args)
			wrote, deleted := false, false
			a := mock(t, func(req *http.Request) (int, string) {
				path := req.URL.Path[5:]
				if req.Method == "GET" && path == tc.read {
					if wrote && tc.name == "domain_contact" {
						return 200, `{"domain_contact_id":1,"pending_contact_id":3}`
					}
					return 200, tc.reply
				}
				if req.Method+" "+path == tc.write {
					var got map[string]any
					if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
						t.Fatal(err)
					}
					if tc.name == "domain_nameservers" && got["nameservers"].([]any)[0] == "b.test" {
						got["nameservers"] = []any{"a.test", "b.test"}
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatal(got, want)
					}
					wrote = true
					return 200, "{}"
				}
				if tc.remove && req.Method == "DELETE" && path == d.Id() {
					deleted = true
					return 200, "{}"
				}
				t.Fatal(req.Method, path)
				return 500, "{}"
			})
			ctx := context.Background()
			if diags := r.CreateContext(ctx, d, a); diags.HasError() || !wrote || d.Id() == "" {
				t.Fatal(diags)
			}
			if diags := r.ReadContext(ctx, d, a); diags.HasError() {
				t.Fatal(diags)
			}
			if tc.remove {
				if !r.DeleteContext(ctx, d, a).HasError() {
					t.Fatal("unguarded deletion")
				}
				d.Set("allow_destroy", true)
			}
			if diags := r.DeleteContext(ctx, d, a); diags.HasError() || d.Id() != "" || deleted != tc.remove {
				t.Fatal(diags)
			}
		})
	}
}
