package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Only the test executable can redirect the provider to the loopback fixture.
func TestMain(m *testing.M) {
	if addr := os.Getenv("CASPERLAB_TEST_FIXTURE"); strings.HasPrefix(addr, "127.0.0.1:") && os.Getenv("TF_PLUGIN_MAGIC_COOKIE") != "" {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		http.DefaultTransport = roundTrip(func(req *http.Request) (*http.Response, error) {
			req.URL.Scheme = "http"
			req.URL.Host = addr
			return transport.RoundTrip(req)
		})
		main()
		return
	}
	os.Exit(m.Run())
}

func TestSchema(t *testing.T) {
	if err := provider().InternalValidate(); err != nil {
		t.Fatal(err)
	}
}
func TestRecordIdentity(t *testing.T) {
	for _, r := range []record{{"TXT", "@", "x/y=z", 0}, {"A", "*", "192.0.2.1", 0}, {"AAAA", "demo", "2001:db8::1", 0}, {"CNAME", "www", "Example.org.", 0}} {
		domain, parsed, err := parseID(identity(42, r))
		if err != nil || parsed != r || domain != 42 {
			t.Fatal(parsed, err)
		}
	}
	for _, input := range []string{"0/A/www/192.0.2.1", "1/A/@/bad", "1/AAAA/@/127.0.0.1", "1/NS/@/ns.test", "1/TXT/@/a  b", "1/CNAME/www/bad"} {
		if _, _, err := parseID(input); err == nil {
			t.Fatal(input)
		}
	}
	if (record{Type: "AAAA", Content: "2001:0db8::1"}).key() != "2001:db8::1" {
		t.Fatal("IPv6 normalization")
	}
	if (record{Type: "CNAME", Content: "WWW.Example.org."}).key() != "www.example.org" {
		t.Fatal("host normalization")
	}
}

func mock(t *testing.T, reply func(*http.Request) (int, string)) *api {
	t.Helper()
	return &api{token: "dummy", client: &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "lk.casperlab.ru" || req.URL.Scheme != "https" || req.Header.Get("Authorization") != "Bearer dummy" {
			t.Fatal("bad API request")
		}
		code, body := reply(req)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
}

func TestInventory(t *testing.T) {
	page := 0
	a := mock(t, func(req *http.Request) (int, string) {
		page++
		if req.URL.RequestURI() != fmt.Sprintf("/api/vms?page=%d", page) {
			t.Fatal(req.URL)
		}
		return 200, fmt.Sprintf(`{"current_page":%d,"last_page":2,"next_page_url":"https://example.org","data":[{"id":%d,"user_data":"private","name":"demo"}]}`, page, 3-page)
	})
	r := provider().DataSourcesMap["casperlab_vps"]
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{})
	if diags := r.ReadContext(context.Background(), d, a); diags.HasError() {
		t.Fatal(diags)
	}
	items := d.Get("items").([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != 1 || strings.Contains(fmt.Sprint(items), "private") {
		t.Fatal(items)
	}
}

func TestSafeRefresh(t *testing.T) {
	for _, code := range []int{200, 403, 429, 503} {
		a := mock(t, func(req *http.Request) (int, string) {
			if req.Method != "GET" {
				t.Fatal("unexpected write")
			}
			return code, `{"records":[{"type":"A","subdomain":"www","content":"192.0.2.2"}],"message":"private"}`
		})
		r := dnsResource()
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"domain_id": 42, "type": "A", "subdomain": "www", "content": "192.0.2.1"})
		d.SetId("42/A/www/192.0.2.1")
		diags := r.ReadContext(context.Background(), d, a)
		if diags.HasError() != (code != 200) || (d.Id() == "") != (code == 200) || strings.Contains(fmt.Sprint(diags), "private") {
			t.Fatal(code, diags, d.Id())
		}
	}
}

func TestTerraformLifecycle(t *testing.T) {
	tf := os.Getenv("TF_CLI")
	if tf == "" {
		t.Skip("set TF_CLI to an absolute path to run Terraform CLI against the fixture")
	}
	var mu sync.Mutex
	records := []record{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/domains/42/dns" || r.Header.Get("Authorization") != "Bearer dummy" {
			http.Error(w, "bad request", 400)
			return
		}
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(zone{Records: records, Editable: true})
			return
		}
		var payload struct {
			record
			Old *record `json:"old"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.validate() != nil {
			http.Error(w, "invalid", 422)
			return
		}
		switch r.Method {
		case "POST":
			if len(records) != 0 {
				http.Error(w, "duplicate", 422)
				return
			}
			payload.TTL = 3600
			records = append(records, payload.record)
		case "PUT":
			if len(records) != 1 || payload.Old == nil || payload.Old.Content != records[0].Content || payload.TTL != 600 {
				http.Error(w, "old record or ttl mismatch", 422)
				return
			}
			records[0] = payload.record
		case "DELETE":
			if len(records) != 1 || records[0].Content != payload.Content {
				http.Error(w, "wrong deletion", 422)
				return
			}
			records = []record{}
		default:
			http.Error(w, "unexpected method", 400)
			return
		}
		io.WriteString(w, `{"message":"ok"}`)
	}))
	defer server.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "mirror", "registry.terraform.io", "casperlab", "casperlab", "1.0.0", runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	name := "terraform-provider-casperlab_v1.0.0"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dest, name), data, 0755); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile("examples/dns/main.tf")
	if err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(string(config))
	run := func(args ...string) {
		cmd := exec.Command(tf, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CHECKPOINT_DISABLE=1", "TF_INPUT=0", "TF_VAR_domain_id=42", "CASPERLAB_API_TOKEN=dummy", "CASPERLAB_TEST_FIXTURE="+server.Listener.Addr().String())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("init", "-plugin-dir=mirror")
	run("apply", "-auto-approve")
	run("plan", "-detailed-exitcode")
	write(strings.Replace(string(config), `"192.0.2.10"`, "\"192.0.2.11\"\n  ttl = 600", 1))
	run("apply", "-auto-approve")
	run("state", "rm", "casperlab_dns_record.demo")
	run("import", "casperlab_dns_record.demo", "42/A/tf-demo/192.0.2.11")
	run("plan", "-detailed-exitcode")
	run("destroy", "-auto-approve")
	mu.Lock()
	defer mu.Unlock()
	if len(records) != 0 {
		t.Fatal("record not removed")
	}
}
