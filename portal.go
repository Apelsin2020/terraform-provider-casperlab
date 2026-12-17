package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"strings"
)

// A portal resource owns only the fields listed in keys. Removal of a setting
// leaves it in place. Only bindings and forwarding have explicit DELETE routes.
func portalResource(kind string) *schema.Resource {
	id, prefix := "domain_id", "domains"
	if kind == "service_monitor" {
		id, prefix = "service_id", "services"
	}
	fields := map[string]*schema.Schema{id: resourceID()}
	var keys []string
	add := func(key string, f *schema.Schema) { fields[key] = f; keys = append(keys, key) }
	flag := func() *schema.Schema { return &schema.Schema{Type: schema.TypeBool, Required: true} }
	str := func() *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Required: true, ValidateFunc: validation.StringIsNotEmpty}
	}
	list := func(min, max int) *schema.Schema {
		return &schema.Schema{Type: schema.TypeSet, Required: true, MinItems: min, MaxItems: max, Elem: &schema.Schema{Type: schema.TypeString}}
	}
	method, readSuffix := "PUT", ""
	suffix := "/" + strings.ReplaceAll(strings.SplitN(kind, "_", 2)[1], "_", "-")
	removable := false
	switch kind {
	case "service_monitor":
		readSuffix = suffix
		add("url", str())
		add("interval_minutes", &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntInSlice([]int{1, 3, 5, 10, 15, 30, 60})})
		add("keyword", &schema.Schema{Type: schema.TypeString, Optional: true, Default: ""})
		add("paused", flag())
	case "domain_nameservers":
		add("nameservers", list(2, 4))
	case "domain_lock":
		add("locked", flag())
	case "domain_privacy":
		add("enabled", flag())
	case "domain_contact":
		add("domain_contact_id", &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(1)})
	case "domain_dnssec":
		method, readSuffix = "POST", suffix
		add("enabled", flag())
		records := list(0, 8)
		records.Required = false
		records.Optional = true
		add("records", records)
	case "domain_hosting":
		method, readSuffix, removable = "POST", suffix, true
		add("service_id", resourceID())
	case "domain_forward":
		readSuffix, removable = "/forwarding", true
		add("target_url", str())
		add("code", &schema.Schema{Type: schema.TypeInt, Optional: true, Default: 301, ValidateFunc: validation.IntInSlice([]int{301, 302})})
	case "domain_mail_forwards":
		readSuffix, removable = "/forwarding", true
		add("aliases", &schema.Schema{Type: schema.TypeSet, Required: true, MinItems: 1, MaxItems: 10, Elem: &schema.Resource{Schema: map[string]*schema.Schema{"alias": str(), "targets": list(1, 5)}}})
	}
	base := func(d *schema.ResourceData) string { return fmt.Sprintf("%s/%d", prefix, d.Get(id)) }
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		var row map[string]any
		if err := meta.(*api).request(ctx, "GET", base(d)+readSuffix, nil, &row); err != nil {
			return diag.FromErr(err)
		}
		if row == nil {
			return diag.FromErr(errResponse)
		}
		switch kind {
		case "service_monitor":
			row, _ = row["monitor"].(map[string]any)
			if row != nil && row["keyword"] == nil {
				row["keyword"] = ""
			}
		case "domain_privacy", "domain_lock":
			row, _ = row["security"].(map[string]any)
			if kind == "domain_privacy" && row != nil {
				row["enabled"] = row["privacy"]
			}
		case "domain_contact":
			if row["pending_contact_id"] != nil {
				row["domain_contact_id"] = row["pending_contact_id"]
			}
		case "domain_dnssec":
			state, _ := row["dnssec"].(map[string]any)
			switch state["status"] {
			case "updating":
				return nil
			case "enabled", "disabled":
				row["enabled"] = state["status"] == "enabled"
			default:
				return diag.Errorf("DNSSEC status unavailable")
			}
			row["records"] = []any{}
			if row["mode"] == "keys" && row["enabled"] == true {
				row["records"] = state["records"]
			}
		case "domain_hosting":
			value, ok := row["current"]
			if !ok {
				return diag.FromErr(errResponse)
			}
			if value == nil {
				d.SetId("")
				return nil
			}
			row["service_id"] = value
		case "domain_forward":
			value, ok := row["redirect"]
			if !ok {
				return diag.FromErr(errResponse)
			}
			if value == nil {
				d.SetId("")
				return nil
			}
			row, _ = value.(map[string]any)
		case "domain_mail_forwards":
			items, ok := row["mail"].([]any)
			if !ok {
				return diag.FromErr(errResponse)
			}
			if len(items) == 0 {
				d.SetId("")
				return nil
			}
			aliases := []any{}
			for _, item := range items {
				entry, _ := item.(map[string]any)
				if entry["alias"] == nil || entry["targets"] == nil {
					return diag.FromErr(errResponse)
				}
				aliases = append(aliases, map[string]any{"alias": entry["alias"], "targets": entry["targets"]})
			}
			row["aliases"] = aliases
		}
		for _, k := range keys {
			if row[k] == nil {
				return diag.FromErr(errResponse)
			}
			if err := d.Set(k, row[k]); err != nil {
				return diag.FromErr(err)
			}
		}
		return nil
	}
	write := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		a := meta.(*api)
		a.writes.Lock()
		defer a.writes.Unlock()
		body := map[string]any{}
		for _, key := range keys {
			val := d.Get(key)
			if set, ok := val.(*schema.Set); ok {
				val = set.List()
			}
			body[key] = val
		}
		if kind == "domain_mail_forwards" {
			aliases := []any{}
			for _, item := range body["aliases"].([]any) {
				entry := item.(map[string]any)
				aliases = append(aliases, map[string]any{"alias": entry["alias"], "targets": entry["targets"].(*schema.Set).List()})
			}
			body["aliases"] = aliases
		}
		if kind == "domain_dnssec" {
			if len(body["records"].([]any)) > 0 {
				if body["enabled"] != true {
					return diag.Errorf("remove records when disabling DNSSEC")
				}
				delete(body, "enabled")
			} else {
				delete(body, "records")
			}
		}
		if kind == "domain_contact" {
			var current map[string]any
			if err := a.request(ctx, "GET", base(d), nil, &current); err != nil {
				return diag.FromErr(err)
			}
			value := current["domain_contact_id"]
			if current["pending_contact_id"] != nil {
				value = current["pending_contact_id"]
			}
			if value == float64(body["domain_contact_id"].(int)) {
				d.SetId(base(d) + suffix)
				return nil
			}
		}
		var result any
		if err := a.request(ctx, method, base(d)+suffix, body, &result); err != nil {
			return diag.FromErr(err)
		}
		d.SetId(base(d) + suffix)
		return read(ctx, d, meta)
	}
	res := &schema.Resource{Schema: fields, CreateContext: write, ReadContext: read, UpdateContext: write, DeleteContext: detachOption}
	if removable {
		fields["allow_destroy"] = &schema.Schema{Type: schema.TypeBool, Optional: true, Default: false}
		res.UpdateContext = func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			for _, key := range keys {
				if d.HasChange(key) {
					return write(ctx, d, meta)
				}
			}
			return read(ctx, d, meta)
		}
		res.DeleteContext = func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if !d.Get("allow_destroy").(bool) {
				return diag.Errorf("apply allow_destroy=true separately before deleting this binding")
			}
			a := meta.(*api)
			a.writes.Lock()
			defer a.writes.Unlock()
			if kind == "domain_hosting" {
				var current map[string]any
				if err := a.request(ctx, "GET", base(d)+suffix, nil, &current); err != nil {
					return diag.FromErr(err)
				}
				if current["current"] != float64(d.Get("service_id").(int)) {
					return diag.Errorf("hosting binding changed")
				}
			}
			var result any
			if err := a.request(ctx, "DELETE", base(d)+suffix, nil, &result); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		}
	}
	return res
}
