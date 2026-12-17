package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"net/http"
	"testing"
)

func TestManagement(t *testing.T) {
	for _, tc := range []struct {
		name     string
		config   map[string]any
		requests []string
		replies  []string
	}{
		{"backup_settings", map[string]any{"vm_id": 7, "enabled": true, "schedule": "daily"},
			[]string{"PUT vms/7/backups/settings", "GET vms/7/backups", "GET vms/7/backups"},
			[]string{"{}", `{"enabled":true,"schedule":"daily"}`, `{"enabled":false,"schedule":"weekly"}`}},
		{"firewall", map[string]any{"vm_id": 7, "enabled": true, "policy_in": "DROP", "rules": []any{map[string]any{"type": "in", "action": "ACCEPT", "proto": "tcp", "dport": "22"}}},
			[]string{"PUT vms/7/firewall", "GET vms/7/firewall", "GET vms/7/firewall"},
			[]string{"{}", `{"enabled":true,"policy_in":"DROP","rules":[{"type":"in","action":"ACCEPT","proto":"tcp","dport":"22","source":null,"enable":true}]}`, `{"enabled":false,"policy_in":"ACCEPT","rules":[]}`}},
		{"ssl_auto_renew", map[string]any{"certificate_id": 7, "auto_renew": false},
			[]string{"PUT ssl/7/auto-renew", "GET ssl/7", "GET ssl/7"},
			[]string{"{}", `{"auto_renew":false}`, `{"auto_renew":true}`}},
		{"snapshot", map[string]any{"vm_id": 7, "name": "demo"},
			[]string{"POST vms/7/snapshots", "GET vms/7/snapshots", "DELETE vms/7/snapshots/demo"},
			[]string{`{"name":"demo"}`, `[{"name":"demo"}]`, "{}"}},
		{"webhook", map[string]any{"url": "https://example.org/hook", "events": []any{"ticket.replied"}, "enabled": true},
			[]string{"POST webhooks", "GET webhooks", "PUT webhooks/9", "DELETE webhooks/9"},
			[]string{`{"endpoint":{"id":9,"url":"https://example.org/hook","events":["ticket.replied"],"enabled":true},"secret":"secret"}`, `{"endpoints":[{"id":9,"url":"https://example.org/hook","events":["ticket.replied"],"enabled":true}]}`, `{"endpoint":{"id":9,"url":"https://example.org/hook","events":["ticket.replied"],"enabled":false}}`, "{}"}},
		{"vps_clone", map[string]any{"source_vm_id": 42, "product_id": 3, "billing_period": 1, "hostname": "clone", "ssh_keys": "public"},
			[]string{"POST vms/42/clone", "GET services/9", "GET services/9", "DELETE services/9"},
			[]string{`{"service":{"id":9}}`, `{"id":9,"type":"vps","product_id":3,"vm":{"id":7}}`, `{"id":9,"type":"vps","product_id":3,"vm":{"id":7}}`, "{}"}},
		{"image", map[string]any{"vm_id": 7, "name": "demo"},
			[]string{"POST vms/7/images", "GET vms/images", "DELETE vms/images/9"},
			[]string{`{"image":{"id":9,"status":"creating"}}`, `{"images":[{"id":9,"status":"ready","name":"demo"}]}`, "{}"}},
		{"iso", map[string]any{"name": "demo", "url": "https://example.org/demo.iso"},
			[]string{"POST vms/images/iso", "GET vms/images", "DELETE vms/images/9"},
			[]string{`{"image":{"id":9,"status":"creating"}}`, `{"images":[{"id":9,"status":"ready","name":"demo"}]}`, "{}"}},
		{"user_data", map[string]any{"vm_id": 7, "user_data": "#cloud-config"},
			[]string{"PUT vms/7/user-data", "GET vms/7"},
			[]string{"{}", `{"user_data":"#cloud-config\n"}`}},
		{"speed", map[string]any{"vm_id": 7, "mbps": 500, "monthly": 10, "charge": 7},
			[]string{"GET vms/7/traffic", "PUT vms/7/speed", "GET vms/7/traffic"},
			[]string{`{"speed_mbps":100,"speed_options":[{"mbps":500,"monthly":10,"charge":7}]}`, `{"speed_mbps":500,"speed_options":[{"mbps":0}]}`, `{"speed_mbps":500,"speed_options":[{"mbps":0}]}`}},
		{"disk", map[string]any{"vm_id": 7, "size_gb": 20},
			[]string{"POST vms/7/disks", "GET vms/7/disks", "PUT vms/7/disks/9", "GET vms/7/disks", "DELETE vms/7/disks/9"},
			[]string{`{"volume":{"id":9,"size_gb":20}}`, `{"volumes":[{"id":9,"size_gb":20}]}`, "{}", `{"volumes":[{"id":9,"size_gb":30}]}`, "{}"}},
		{"ipv4", map[string]any{"vm_id": 7},
			[]string{"POST vms/7/ips", "GET vms/7/ips/quote", "DELETE vms/7/ips/9"},
			[]string{`{"ip":{"id":9,"ip_address":"192.0.2.1"}}`, `{"ips":[{"id":9,"kind":"extra","version":4,"ip_address":"192.0.2.1"}]}`, "{}"}},
		{"system_disk", map[string]any{"vm_id": 7, "size_gb": 30},
			[]string{"GET vms/7/disks", "POST vms/7/disks/system", "GET vms/7/disks"},
			[]string{`{"system":{"size_gb":20}}`, "{}", `{"system":{"size_gb":30}}`}},
		{"offsite", map[string]any{"vm_id": 7, "enabled": true},
			[]string{"GET vms/7/offsite", "POST vms/7/offsite", "GET vms/7/offsite", "GET vms/7/offsite", "DELETE vms/7/offsite"},
			[]string{`{"enabled":false}`, "{}", `{"enabled":true}`, `{"enabled":true}`, "{}"}},
		{"ptr", map[string]any{"vm_id": 7, "ip_id": 9, "ptr": "mail.example.org"},
			[]string{"GET vms/7/ips/quote", "PUT vms/7/ips/9/ptr", "GET vms/7/ips/quote"},
			[]string{`{"ips":[{"id":9}]}`, "{}", `{"ips":[{"id":9,"ptr":"mail.example.org"}]}`}},
		{"ipv6", map[string]any{"vm_id": 7},
			[]string{"GET vms/7/ips/quote", "POST vms/7/ip6", "GET vms/7/ips/quote"},
			[]string{`{"ips":[]}`, `{"ip":{"ip_address":"2001:db8::1"}}`, `{"ips":[{"version":6,"kind":"primary","ip_address":"2001:db8::1"}]}`}},
		{"alerts", map[string]any{"vm_id": 7, "cpu": 90, "mem": 85, "disk": 0, "down": true, "cooldown_hours": 1},
			[]string{"PUT vms/7/alerts", "GET vms/7", "GET vms/7"},
			[]string{"{}", `{"alert_settings":{"cpu":90,"mem":85,"disk":0,"down":true,"cooldown_hours":1}}`, `{"alert_settings":{"cpu":90,"mem":85,"disk":0,"down":true,"cooldown_hours":1}}`}},
		{"vps", map[string]any{"product_id": 3, "region_id": 1, "iso_image_id": 2, "hostname": "demo", "ssh_keys": "public", "billing_period": 1},
			[]string{"GET products?category=vps", "POST orders", "GET services/9", "GET services/9", "POST vms/7/plan", "GET services/9", "DELETE services/9"},
			[]string{`[{"id":3,"category":"vps"}]`, `{"service":{"id":9}}`, `{"id":9,"type":"vps","product_id":3,"vm":{"id":7}}`, `{"id":9,"type":"vps","product_id":3,"vm":{"id":7}}`, "{}", `{"id":9,"type":"vps","product_id":4,"vm":{"id":7}}`, "{}"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := 0
			a := mock(t, func(r *http.Request) (int, string) {
				got := fmt.Sprintf("%s %s", r.Method, r.URL.RequestURI()[5:])
				if i >= len(tc.requests) || got != tc.requests[i] {
					t.Fatal(i, got)
				}
				i++
				return 200, tc.replies[i-1]
			})
			res := provider().ResourcesMap["casperlab_"+tc.name]
			d := schema.TestResourceDataRaw(t, res.Schema, tc.config)
			ctx := context.Background()
			check := func(diags diag.Diagnostics) {
				if diags.HasError() {
					t.Fatal(diags)
				}
			}
			check(res.CreateContext(ctx, d, a))
			check(res.ReadContext(ctx, d, a))
			if d.Id() == "" {
				t.Fatal("missing id")
			}
			if tc.name == "disk" || tc.name == "ipv4" || tc.name == "image" || tc.name == "iso" || tc.name == "vps_clone" {
				if !res.DeleteContext(ctx, d, a).HasError() {
					t.Fatal("unguarded deletion")
				}
				d.Set("allow_destroy", true)
				if tc.name == "disk" {
					d.Set("size_gb", 30)
					check(res.UpdateContext(ctx, d, a))
				}
			}
			if tc.name == "offsite" {
				d.Set("enabled", false)
				check(res.UpdateContext(ctx, d, a))
			}
			if tc.name == "webhook" {
				d.Set("enabled", false)
				check(res.UpdateContext(ctx, d, a))
			}
			if tc.name == "vps" {
				if !res.DeleteContext(ctx, d, a).HasError() {
					t.Fatal("unguarded cancellation")
				}
				d.Set("product_id", 4)
				d.Set("allow_destroy", true)
				check(res.UpdateContext(ctx, d, a))
			}
			check(res.DeleteContext(ctx, d, a))
			if d.Id() != "" || i != len(tc.requests) {
				t.Fatal(d.Id(), i)
			}
		})
	}
}

func TestSpeedRejectsChangedQuote(t *testing.T) {
	r := speedResource()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"vm_id": 7, "mbps": 500, "monthly": 10, "charge": 7})
	a := mock(t, func(r *http.Request) (int, string) {
		if r.Method != "GET" {
			t.Fatal("unexpected charge")
		}
		return 200, `{"speed_mbps":100,"speed_options":[{"mbps":500,"monthly":10,"charge":8}]}`
	})
	if !r.CreateContext(context.Background(), d, a).HasError() {
		t.Fatal("stale quote accepted")
	}
}
