package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"regexp"
	"strconv"
)

func vpsResource() *schema.Resource {
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		var s struct {
			ID      int
			Type    string
			Product int `json:"product_id"`
			VM      struct{ ID int }
		}
		if err := meta.(*api).request(ctx, "GET", "services/"+d.Id(), nil, &s); err != nil {
			return diag.FromErr(err)
		}
		if strconv.Itoa(s.ID) != d.Id() || s.Type != "vps" || s.Product < 1 {
			return diag.FromErr(errResponse)
		}
		if err := d.Set("product_id", s.Product); err != nil {
			return diag.FromErr(err)
		}
		if err := d.Set("vm_id", s.VM.ID); err != nil {
			return diag.FromErr(err)
		}
		return nil
	}
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"product_id": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(1)},
			"region_id":  resourceID(), "iso_image_id": resourceID(),
			"billing_period": {Type: schema.TypeInt, Required: true, ForceNew: true, ValidateFunc: validation.IntInSlice([]int{0, 1, 3, 6, 12})},
			"ssh_keys":       {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringIsNotEmpty},
			"hostname":       {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringIsNotEmpty},
			"vm_id":          {Type: schema.TypeInt, Computed: true},
			"reboot":         {Type: schema.TypeBool, Optional: true, Default: false},
			"allow_destroy":  {Type: schema.TypeBool, Optional: true, Default: false},
		},
		ReadContext: read,
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			a := meta.(*api)
			var products []struct {
				ID       int
				Category string
			}
			if err := a.request(ctx, "GET", "products?category=vps", nil, &products); err != nil {
				return diag.FromErr(err)
			}
			valid := false
			for _, p := range products {
				if p.ID == d.Get("product_id") && p.Category == "vps" {
					valid = true
				}
			}
			if !valid {
				return diag.Errorf("expected an active VPS product")
			}
			body := map[string]any{}
			for _, k := range []string{"product_id", "region_id", "iso_image_id", "ssh_keys", "hostname", "billing_period"} {
				body[k] = d.Get(k)
			}
			var result struct{ Service struct{ ID int } }
			if err := a.request(ctx, "POST", "orders", body, &result); err != nil {
				return diag.FromErr(err)
			}
			if result.Service.ID < 1 {
				return diag.FromErr(errResponse)
			}
			d.SetId(strconv.Itoa(result.Service.ID))
			return read(ctx, d, meta)
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if d.HasChange("product_id") {
				id := d.Get("vm_id").(int)
				if id < 1 {
					return diag.Errorf("VM is still provisioning")
				}
				var result any
				if err := meta.(*api).request(ctx, "POST", fmt.Sprintf("vms/%d/plan", id), map[string]any{"product_id": d.Get("product_id"), "reboot": d.Get("reboot")}, &result); err != nil {
					return diag.FromErr(err)
				}
			}
			return read(ctx, d, meta)
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if !d.Get("allow_destroy").(bool) {
				return diag.Errorf("apply allow_destroy=true separately before cancelling the VPS service")
			}
			var result any
			if err := meta.(*api).request(ctx, "DELETE", "services/"+d.Id(), nil, &result); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		},
	}
}

func snapshotResource() *schema.Resource {
	path := func(d *schema.ResourceData) string { return fmt.Sprintf("vms/%d/snapshots", d.Get("vm_id")) }
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"vm_id": resourceID(),
			"name":  {Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringMatch(regexp.MustCompile("^[A-Za-z][A-Za-z0-9_-]{0,39}$"), "invalid snapshot name")},
		},
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var result struct{ Name string }
			if err := meta.(*api).request(ctx, "POST", path(d), map[string]any{"name": d.Get("name")}, &result); err != nil {
				return diag.FromErr(err)
			}
			if result.Name != d.Get("name") {
				return diag.FromErr(errResponse)
			}
			d.SetId(path(d) + "/" + result.Name)
			return nil
		},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var list []struct{ Name string }
			if err := meta.(*api).request(ctx, "GET", path(d), nil, &list); err != nil {
				return diag.FromErr(err)
			}
			if list == nil {
				return diag.FromErr(errResponse)
			}
			for _, item := range list {
				if item.Name == d.Get("name") {
					return nil
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var result any
			if err := meta.(*api).request(ctx, "DELETE", path(d)+"/"+d.Get("name").(string), nil, &result); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		},
	}
}
