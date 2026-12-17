package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"strconv"
)

func resourceID() *schema.Schema {
	return &schema.Schema{Type: schema.TypeInt, Required: true, ForceNew: true, ValidateFunc: validation.IntAtLeast(1)}
}
func choice(names ...string) *schema.Schema {
	return &schema.Schema{Type: schema.TypeString, Required: true, ValidateFunc: validation.StringInSlice(names, false)}
}

func settingsResource(kind string) *schema.Resource {
	id, readPath, writePath := "vm_id", "vms/%d/backups", "vms/%d/backups/settings"
	fields := map[string]*schema.Schema{"enabled": {Type: schema.TypeBool, Required: true}}
	switch kind {
	case "alerts":
		readPath, writePath = "vms/%d", "vms/%d/alerts"
		fields = map[string]*schema.Schema{
			"down":           {Type: schema.TypeBool, Required: true},
			"cooldown_hours": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(1, 72)},
		}
		for _, k := range []string{"cpu", "mem", "disk"} {
			fields[k] = &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.Any(validation.IntInSlice([]int{0}), validation.IntBetween(50, 100))}
		}
	case "backup":
		fields["schedule"] = choice("daily", "weekly")
	case "ssl":
		id, readPath, writePath = "certificate_id", "ssl/%d", "ssl/%d/auto-renew"
		fields = map[string]*schema.Schema{"auto_renew": {Type: schema.TypeBool, Required: true}}
	case "firewall":
		readPath, writePath = "vms/%d/firewall", "vms/%d/firewall"
		fields["policy_in"] = choice("ACCEPT", "DROP")
		rule := map[string]*schema.Schema{"type": choice("in", "out"), "action": choice("ACCEPT", "DROP", "REJECT"),
			"enable": {Type: schema.TypeBool, Optional: true, Default: true}}
		for _, key := range []string{"proto", "dport", "source", "comment"} {
			rule[key] = &schema.Schema{Type: schema.TypeString, Optional: true}
		}
		fields["rules"] = &schema.Schema{Type: schema.TypeList, Required: true, Elem: &schema.Resource{Schema: rule}}
	}
	fields[id] = resourceID()
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		var data map[string]any
		if err := meta.(*api).request(ctx, "GET", fmt.Sprintf(readPath, d.Get(id)), nil, &data); err != nil {
			return diag.FromErr(err)
		}
		if kind == "alerts" {
			data, _ = data["alert_settings"].(map[string]any)
		}
		for k := range fields {
			if k == id {
				continue
			}
			if data[k] == nil {
				return diag.FromErr(errResponse)
			}
			if err := d.Set(k, data[k]); err != nil {
				return diag.FromErr(err)
			}
		}
		return nil
	}
	write := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		body := map[string]any{}
		for k := range fields {
			if k != id {
				body[k] = d.Get(k)
			}
		}
		var result any
		if err := meta.(*api).request(ctx, "PUT", fmt.Sprintf(writePath, d.Get(id)), body, &result); err != nil {
			return diag.FromErr(err)
		}
		d.SetId(strconv.Itoa(d.Get(id).(int)))
		return read(ctx, d, meta)
	}
	return &schema.Resource{Schema: fields, ReadContext: read, CreateContext: write, UpdateContext: write, DeleteContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics { d.SetId(""); return nil }}
}
