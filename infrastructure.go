package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"strconv"
)

func vmPath(d *schema.ResourceData, suffix string) string {
	return fmt.Sprintf("vms/%d%s", d.Get("vm_id"), suffix)
}

type address struct {
	ID      int
	Version int
	Kind    string
	PTR     string
	Address string `json:"ip_address"`
}

func addresses(ctx context.Context, a *api, d *schema.ResourceData) ([]address, error) {
	var response struct{ IPs []address }
	if err := a.request(ctx, "GET", vmPath(d, "/ips/quote"), nil, &response); err != nil {
		return nil, err
	}
	if response.IPs == nil {
		return nil, errResponse
	}
	return response.IPs, nil
}

type volume struct {
	ID   int
	Size int `json:"size_gb"`
}
type disks struct {
	System  volume
	Volumes []volume
}

func diskSize() *schema.Schema {
	return &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(1, 100000)}
}

func noShrink(_ context.Context, d *schema.ResourceDiff, _ any) error {
	old, next := d.GetChange("size_gb")
	if d.NewValueKnown("size_gb") && old.(int) > next.(int) {
		return fmt.Errorf("disk size cannot decrease")
	}
	return nil
}

// Extra volumes and additional IPv4 addresses have distinct server-assigned IDs.
// Destroy is guarded independently of the parent VPS.
func extraResource(disk bool) *schema.Resource {
	suffix := "/ips"
	fields := map[string]*schema.Schema{
		"vm_id":         resourceID(),
		"allow_destroy": {Type: schema.TypeBool, Optional: true, Default: false},
	}
	if disk {
		suffix = "/disks"
		fields["size_gb"] = diskSize()
	} else {
		fields["address"] = &schema.Schema{Type: schema.TypeString, Computed: true}
	}
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		a := meta.(*api)
		if disk {
			var data disks
			if err := a.request(ctx, "GET", vmPath(d, suffix), nil, &data); err != nil {
				return diag.FromErr(err)
			}
			if data.Volumes == nil {
				return diag.FromErr(errResponse)
			}
			for _, v := range data.Volumes {
				if strconv.Itoa(v.ID) == d.Id() {
					if v.Size < 1 {
						return diag.FromErr(errResponse)
					}
					if err := d.Set("size_gb", v.Size); err != nil {
						return diag.FromErr(err)
					}
					return nil
				}
			}
		} else {
			ips, err := addresses(ctx, a, d)
			if err != nil {
				return diag.FromErr(err)
			}
			for _, ip := range ips {
				if strconv.Itoa(ip.ID) == d.Id() {
					if ip.Version != 4 || ip.Kind != "extra" || ip.Address == "" {
						return diag.FromErr(errResponse)
					}
					if err := d.Set("address", ip.Address); err != nil {
						return diag.FromErr(err)
					}
					return nil
				}
			}
		}
		d.SetId("")
		return nil
	}
	r := &schema.Resource{Schema: fields, ReadContext: read,
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var data struct {
				Volume volume
				IP     address
			}
			var body any
			if disk {
				body = map[string]any{"size_gb": d.Get("size_gb")}
			}
			if err := meta.(*api).request(ctx, "POST", vmPath(d, suffix), body, &data); err != nil {
				return diag.FromErr(err)
			}
			id := data.IP.ID
			if disk {
				id = data.Volume.ID
			}
			if id < 1 {
				return diag.FromErr(errResponse)
			}
			d.SetId(strconv.Itoa(id))
			if !disk {
				if data.IP.Address == "" {
					return diag.FromErr(errResponse)
				}
				if err := d.Set("address", data.IP.Address); err != nil {
					return diag.FromErr(err)
				}
			}
			return nil
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if disk && d.HasChange("size_gb") {
				old, next := d.GetChange("size_gb")
				if old.(int) > next.(int) {
					return diag.Errorf("cannot shrink a disk")
				}
				var result any
				if err := meta.(*api).request(ctx, "PUT", vmPath(d, suffix+"/"+d.Id()), map[string]any{"size_gb": next}, &result); err != nil {
					return diag.FromErr(err)
				}
			}
			return read(ctx, d, meta)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if !d.Get("allow_destroy").(bool) {
				return diag.Errorf("apply allow_destroy=true separately before deleting this resource")
			}
			var body, result any
			if disk {
				body = map[string]bool{"confirm": true}
			}
			if err := meta.(*api).request(ctx, "DELETE", vmPath(d, suffix+"/"+d.Id()), body, &result); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		}}
	if disk {
		r.CustomizeDiff = noShrink
	}
	return r
}

func vmOption(kind string) *schema.Resource {
	fields := map[string]*schema.Schema{"vm_id": resourceID()}
	switch kind {
	case "system_disk":
		fields["size_gb"] = diskSize()
	case "ipv6":
		fields["address"] = &schema.Schema{Type: schema.TypeString, Computed: true}
	case "ptr":
		fields["ip_id"] = resourceID()
		fields["ptr"] = &schema.Schema{Type: schema.TypeString, Required: true}
	case "offsite":
		fields["enabled"] = &schema.Schema{Type: schema.TypeBool, Required: true}
	}
	sync := func(ctx context.Context, d *schema.ResourceData, meta any, apply bool) diag.Diagnostics {
		a := meta.(*api)
		id := strconv.Itoa(d.Get("vm_id").(int))
		method, suffix := "POST", ""
		var body any
		var key string
		var current any
		switch kind {
		case "system_disk":
			var data disks
			if err := a.request(ctx, "GET", vmPath(d, "/disks"), nil, &data); err != nil {
				return diag.FromErr(err)
			}
			if data.System.Size < 1 {
				return diag.FromErr(errResponse)
			}
			key, current = "size_gb", data.System.Size
			if apply && d.Get(key).(int) < data.System.Size {
				return diag.Errorf("cannot shrink the system disk")
			}
			suffix = "/disks/system"
			body = map[string]any{key: d.Get(key)}
		case "offsite":
			var data struct{ Enabled *bool }
			if err := a.request(ctx, "GET", vmPath(d, "/offsite"), nil, &data); err != nil {
				return diag.FromErr(err)
			}
			if data.Enabled == nil {
				return diag.FromErr(errResponse)
			}
			key, current = "enabled", *data.Enabled
			suffix = "/offsite"
			if !d.Get(key).(bool) {
				method = "DELETE"
			}
		case "ptr", "ipv6":
			ips, err := addresses(ctx, a, d)
			if err != nil {
				return diag.FromErr(err)
			}
			if kind == "ipv6" {
				key = "address"
				for _, ip := range ips {
					if ip.Kind == "primary" && ip.Version == 6 {
						current = ip.Address
					}
				}
				if current == nil && !apply {
					d.SetId("")
					return nil
				}
				suffix = "/ip6"
			} else {
				ipID := d.Get("ip_id").(int)
				for _, ip := range ips {
					if ip.ID == ipID {
						current = ip.PTR
					}
				}
				if current == nil {
					return diag.Errorf("IP not assigned to VM")
				}
				id += "/" + strconv.Itoa(ipID)
				key = "ptr"
				method = "PUT"
				suffix = fmt.Sprintf("/ips/%d/ptr", ipID)
				body = map[string]any{key: d.Get(key)}
			}
		}
		if apply && ((kind == "ipv6" && current == nil) || (kind != "ipv6" && current != d.Get(key))) {
			var result struct{ IP address }
			if err := a.request(ctx, method, vmPath(d, suffix), body, &result); err != nil {
				return diag.FromErr(err)
			}
			current = d.Get(key)
			if kind == "ipv6" {
				current = result.IP.Address
				if current == "" {
					return diag.FromErr(errResponse)
				}
			}
		}
		if err := d.Set(key, current); err != nil {
			return diag.FromErr(err)
		}
		d.SetId(id)
		return nil
	}
	apply := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		return sync(ctx, d, meta, true)
	}
	r := &schema.Resource{Schema: fields, CreateContext: apply,
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return sync(ctx, d, meta, false)
		},
		DeleteContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics { d.SetId(""); return nil }}
	if kind != "ipv6" {
		r.UpdateContext = apply
	}
	if kind == "system_disk" {
		r.CustomizeDiff = noShrink
	}
	return r
}
