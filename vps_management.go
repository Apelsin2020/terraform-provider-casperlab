package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

func cloneResource() *schema.Resource {
	r := vpsResource()
	delete(r.Schema, "region_id")
	delete(r.Schema, "iso_image_id")
	r.Schema["source_vm_id"] = resourceID()
	r.CreateContext = func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		body := map[string]any{}
		for _, key := range []string{"product_id", "billing_period", "hostname", "ssh_keys"} {
			body[key] = d.Get(key)
		}
		var result struct{ Service struct{ ID int } }
		if err := meta.(*api).request(ctx, "POST", fmt.Sprintf("vms/%d/clone", d.Get("source_vm_id")), body, &result); err != nil {
			return diag.FromErr(err)
		}
		if result.Service.ID < 1 {
			return diag.FromErr(errResponse)
		}
		d.SetId(strconv.Itoa(result.Service.ID))
		return r.ReadContext(ctx, d, meta)
	}
	return r
}

type vmImage struct {
	ID     int
	Status string
	Name   string
}

func imageResource(iso bool) *schema.Resource {
	fields := map[string]*schema.Schema{
		"vm_id":         resourceID(),
		"name":          {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringLenBetween(2, 64)},
		"status":        {Type: schema.TypeString, Computed: true},
		"allow_destroy": {Type: schema.TypeBool, Optional: true, Default: false},
	}
	if iso {
		fields["url"] = &schema.Schema{Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.IsURLWithHTTPS}
		fields["vm_id"] = &schema.Schema{Type: schema.TypeInt, Optional: true, ForceNew: true, ValidateFunc: validation.IntAtLeast(1)}
	}
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		var data struct{ Images []vmImage }
		if err := meta.(*api).request(ctx, "GET", "vms/images", nil, &data); err != nil {
			return diag.FromErr(err)
		}
		if data.Images == nil {
			return diag.FromErr(errResponse)
		}
		for _, item := range data.Images {
			if strconv.Itoa(item.ID) == d.Id() {
				if err := d.Set("status", item.Status); err != nil {
					return diag.FromErr(err)
				}
				if err := d.Set("name", item.Name); err != nil {
					return diag.FromErr(err)
				}
				return nil
			}
		}
		d.SetId("")
		return nil
	}
	return &schema.Resource{Schema: fields, ReadContext: read, UpdateContext: read,
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			path := vmPath(d, "/images")
			body := map[string]any{"name": d.Get("name")}
			if iso {
				path = "vms/images/iso"
				body["url"] = d.Get("url")
				if id, ok := d.GetOk("vm_id"); ok {
					body["vm_id"] = id
				}
			}
			var data struct{ Image vmImage }
			if err := meta.(*api).request(ctx, "POST", path, body, &data); err != nil {
				return diag.FromErr(err)
			}
			if data.Image.ID < 1 {
				return diag.FromErr(errResponse)
			}
			d.SetId(strconv.Itoa(data.Image.ID))
			if err := d.Set("status", data.Image.Status); err != nil {
				return diag.FromErr(err)
			}
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if !d.Get("allow_destroy").(bool) {
				return diag.Errorf("apply allow_destroy=true separately before deleting an image")
			}
			var data any
			if err := meta.(*api).request(ctx, "DELETE", "vms/images/"+d.Id(), nil, &data); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		}}
}

func detachOption(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
	d.SetId("")
	return nil
}

func normalizedData(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n\r\v")
}

func cloudInitResource() *schema.Resource {
	write := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		var result any
		if err := meta.(*api).request(ctx, "PUT", vmPath(d, "/user-data"), map[string]any{"user_data": d.Get("user_data")}, &result); err != nil {
			return diag.FromErr(err)
		}
		d.SetId(strconv.Itoa(d.Get("vm_id").(int)))
		return nil
	}
	return &schema.Resource{
		Schema: map[string]*schema.Schema{"vm_id": resourceID(), "user_data": {Type: schema.TypeString, Required: true, Sensitive: true,
			DiffSuppressFunc: func(_ string, old, next string, _ *schema.ResourceData) bool {
				return normalizedData(old) == normalizedData(next)
			}}},
		CreateContext: write, UpdateContext: write, DeleteContext: detachOption,
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var data map[string]any
			if err := meta.(*api).request(ctx, "GET", vmPath(d, ""), nil, &data); err != nil {
				return diag.FromErr(err)
			}
			raw, ok := data["user_data"]
			if !ok {
				return diag.Errorf("reading cloud-init requires vps:write")
			}
			value, valid := raw.(string)
			if raw != nil && !valid {
				return diag.FromErr(errResponse)
			}
			if normalizedData(value) != normalizedData(d.Get("user_data").(string)) {
				if err := d.Set("user_data", value); err != nil {
					return diag.FromErr(err)
				}
			}
			return nil
		}}
}

type trafficInfo struct {
	Speed   int                                   `json:"speed_mbps"`
	Options []struct{ Mbps, Monthly, Charge int } `json:"speed_options"`
}

// Zero means the base plan. An active paid upgrade always offers a reset to zero.
func (t trafficInfo) upgrade() (int, error) {
	if t.Options == nil {
		return 0, errResponse
	}
	for _, opt := range t.Options {
		if opt.Mbps == 0 {
			if t.Speed != 500 && t.Speed != 1000 {
				return 0, errResponse
			}
			return t.Speed, nil
		}
	}
	return 0, nil
}

func speedResource() *schema.Resource {
	sync := func(ctx context.Context, d *schema.ResourceData, meta any, apply bool) diag.Diagnostics {
		a := meta.(*api)
		var current trafficInfo
		if err := a.request(ctx, "GET", vmPath(d, "/traffic"), nil, &current); err != nil {
			return diag.FromErr(err)
		}
		active, err := current.upgrade()
		if err != nil {
			return diag.FromErr(err)
		}
		if apply && active != d.Get("mbps") {
			found := false
			for _, opt := range current.Options {
				if opt.Mbps == d.Get("mbps") && opt.Monthly == d.Get("monthly") && opt.Charge == d.Get("charge") {
					found = true
					break
				}
			}
			if !found {
				return diag.Errorf("speed offer unavailable or changed, review vps_traffic")
			}
			body := map[string]any{"mbps": d.Get("mbps"), "monthly": d.Get("monthly"), "charge": d.Get("charge")}
			var result trafficInfo
			if err := a.request(ctx, "PUT", vmPath(d, "/speed"), body, &result); err != nil {
				return diag.FromErr(err)
			}
			active, err = result.upgrade()
			if err != nil || active != d.Get("mbps") {
				return diag.FromErr(errResponse)
			}
		}
		if err := d.Set("mbps", active); err != nil {
			return diag.FromErr(err)
		}
		d.SetId(strconv.Itoa(d.Get("vm_id").(int)))
		return nil
	}
	write := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		return sync(ctx, d, meta, true)
	}
	return &schema.Resource{Schema: map[string]*schema.Schema{
		"vm_id":   resourceID(),
		"mbps":    {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntInSlice([]int{0, 500, 1000})},
		"monthly": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(0)},
		"charge":  {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(0)},
	}, CreateContext: write, UpdateContext: write, DeleteContext: detachOption,
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			return sync(ctx, d, meta, false)
		}}
}
