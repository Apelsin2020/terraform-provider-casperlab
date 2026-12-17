package main

import (
	"context"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"net/http"
	"strings"
	"testing"
)

func TestHosting(t *testing.T) {
	domain := "example.org"
	web := `{"template":"default","fastcgi_cache":false,"ssl_force":true,"redirect_mode":"www","stats":false}`
	domains := `[{"domain":"example.org","php":"PHP-8_3","aliases":["www.example.org"],"letsencrypt":true}]`
	mail := `[{"domain":"example.org","antispam":true,"antivirus":false,"catchall":"demo@example.org"}]`
	for _, tc := range []struct {
		name                   string
		args                   map[string]any
		get, reply, write, del string
	}{
		{"domain", nil, "domains", domains, "POST domains", "domains/example.org"},
		{"alias", map[string]any{"alias": "www.example.org"}, "domains", domains, "POST domains/example.org/aliases", "domains/example.org/aliases/www.example.org"},
		{"git", map[string]any{"repo_url": "https://example.org/demo.git", "branch": "main", "composer": false}, "domains/example.org/git", `{"git":{"repo_url":"https://example.org/demo.git","branch":"main","composer":false,"webhook_url":"private"}}`, "PUT domains/example.org/git", "domains/example.org/git"},
		{"ssl", map[string]any{"enabled": true}, "domains", domains, "", ""},
		{"php", map[string]any{"template": "PHP-8_3"}, "domains", domains, "PUT domains/example.org/php", ""},
		{"php_settings", map[string]any{"memory_limit_mb": 128, "upload_max_mb": 0, "max_execution_time": 60, "max_input_vars": 0, "display_errors": false}, "domains/example.org/php-settings", `{"saved":{"memory_limit_mb":128,"max_execution_time":60}}`, "PUT domains/example.org/php-settings", ""},
		{"error_page", map[string]any{"page": "404", "content": "oops"}, "domains/example.org/error-pages", `{"pages":{"404":"oops"}}`, "PUT domains/example.org/error-pages", ""},
		{"web", map[string]any{"template": "default", "fastcgi_cache": false, "ssl_force": true}, "domains/example.org/web", web, "PUT domains/example.org/web", ""},
		{"redirect", map[string]any{"redirect": "www"}, "domains/example.org/web", web, "PUT domains/example.org/web", ""},
		{"stats", map[string]any{"enabled": false}, "domains/example.org/web", web, "PUT domains/example.org/stats", ""},
		{"staging", map[string]any{"mode": "files"}, "stagings", `{"items":[{"id":9,"status":"ready"}]}`, "POST domains/example.org/staging", "stagings/9"},
		{"mail_protection", map[string]any{"antispam": true, "antivirus": false}, "mail", mail, "PUT mail/example.org/protection", ""},
		{"catchall", map[string]any{"email": "demo@example.org"}, "mail", mail, "PUT mail/example.org/catchall", ""},
		{"ssh", map[string]any{"console": true}, "ssh-keys", `{"console":true}`, "PUT ssh", ""},
		{"plan", map[string]any{"product_id": 3}, "plans", `{"current_product_id":3}`, "", ""},
		{"addons", map[string]any{"disk": 1, "sites": 0, "mailboxes": 0, "databases": 0}, "addons", `{"items":[{"kind":"disk","qty":1},{"kind":"sites","qty":0},{"kind":"mailboxes","qty":0},{"kind":"databases","qty":0}]}`, "PUT addons", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := provider().ResourcesMap["casperlab_hosting_"+tc.name]
			args := map[string]any{"service_id": 7}
			if res.Schema["domain"] != nil {
				args["domain"] = domain
			}
			for k, v := range tc.args {
				args[k] = v
			}
			d := schema.TestResourceDataRaw(t, res.Schema, args)
			wrote, deleted := false, false
			a := mock(t, func(r *http.Request) (int, string) {
				prefix := "/api/hosting/7/"
				if !strings.HasPrefix(r.URL.Path, prefix) {
					t.Fatal(r.URL.Path)
				}
				path := strings.TrimPrefix(r.URL.Path, prefix)
				if r.Method == "GET" && path == tc.get {
					return 200, tc.reply
				}
				if r.Method+" "+path == tc.write && !wrote {
					wrote = true
					return 200, `{"id":9}`
				}
				if r.Method == "DELETE" && tc.del != "" && path == tc.del {
					deleted = true
					return 200, "{}"
				}
				t.Fatal(r.Method, path)
				return 500, "{}"
			})
			ctx := context.Background()
			if diags := res.CreateContext(ctx, d, a); diags.HasError() || d.Id() == "" {
				t.Fatal(diags)
			}
			if diags := res.ReadContext(ctx, d, a); diags.HasError() {
				t.Fatal(diags)
			}
			if tc.del != "" {
				if !res.DeleteContext(ctx, d, a).HasError() {
					t.Fatal("unguarded deletion")
				}
				d.Set("allow_destroy", true)
			}
			if diags := res.DeleteContext(ctx, d, a); diags.HasError() || d.Id() != "" || deleted != (tc.del != "") || wrote != (tc.write != "") {
				t.Fatal(diags)
			}
		})
	}
}

func TestHostingEntries(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		args                         map[string]any
		path, get, before, after, id string
	}{
		{"ftp", map[string]any{"domain": "example.org", "username": "demo"}, "domains/example.org/ftp", "domains", "", "[{\"domain\":\"example.org\",\"ftp_users\":[\"u_demo\"]}]", "u_demo"},
		{"http_auth", map[string]any{"domain": "example.org", "username": "demo"}, "domains/example.org/httpauth", "domains/example.org/web", "", "{\"auth_users\":[\"demo\"]}", "demo"},
		{"ssh_key", map[string]any{"key": "ssh-ed25519 AAAA demo"}, "ssh-keys", "ssh-keys", `{"keys":[]}`, `{"keys":[{"id":"demo"}]}`, "demo"},
		{"cron", map[string]any{"min": "0", "hour": "3", "day": "*", "month": "*", "wday": "*", "command": "date"}, "cron", "cron", "[]", `[{"min":"0","hour":"3","day":"*","month":"*","wday":"*","command":"date","job":"1"}]`, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CASPERLAB_FTP_PASSWORD", "dummy-password")
			t.Setenv("CASPERLAB_HTTP_AUTH_PASSWORD", "dummy-password")
			r := hostingEntry(tc.name)
			tc.args["service_id"] = 7
			d := schema.TestResourceDataRaw(t, r.Schema, tc.args)
			created, deleted := false, false
			a := mock(t, func(req *http.Request) (int, string) {
				path := strings.TrimPrefix(req.URL.Path, "/api/hosting/7/")
				if req.Method == "GET" && path == tc.get {
					if !created {
						return 200, tc.before
					}
					return 200, tc.after
				}
				if req.Method == "POST" && path == tc.path && !created {
					created = true
					return 201, `{"ftp_user":"u_demo"}`
				}
				if req.Method == "DELETE" && path == tc.path+"/"+tc.id {
					deleted = true
					return 200, "{}"
				}
				t.Fatal(req.Method, path)
				return 500, "{}"
			})
			ctx := context.Background()
			if diag := r.CreateContext(ctx, d, a); diag.HasError() || d.Id() != tc.id {
				t.Fatal(diag)
			}
			if diag := r.ReadContext(ctx, d, a); diag.HasError() || d.Id() != tc.id {
				t.Fatal(diag)
			}
			if !r.DeleteContext(ctx, d, a).HasError() {
				t.Fatal("unguarded entry removal")
			}
			d.Set("allow_destroy", true)
			if diag := r.DeleteContext(ctx, d, a); diag.HasError() || !deleted || d.Id() != "" {
				t.Fatal(diag)
			}
		})
	}
}
