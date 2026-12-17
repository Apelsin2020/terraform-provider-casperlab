package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

func renewResource() *schema.Resource {
	return &schema.Resource{
		Description: "Manage automatic renewal on an existing service. Destroy only stops tracking this setting.",
		Schema: map[string]*schema.Schema{
			"service_id": {Type: schema.TypeInt, Required: true, ForceNew: true, ValidateFunc: validation.IntAtLeast(1)},
			"enabled":    {Type: schema.TypeBool, Required: true},
		},
		CreateContext: setRenew, UpdateContext: setRenew, ReadContext: readRenew,
		DeleteContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			d.SetId("")
			return nil
		},
		Importer: &schema.ResourceImporter{StateContext: func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
			id, err := strconv.Atoi(d.Id())
			if err != nil || id < 1 {
				return nil, fmt.Errorf("expected a positive service ID")
			}
			if err := d.Set("service_id", id); err != nil {
				return nil, err
			}
			return []*schema.ResourceData{d}, nil
		}},
	}
}

func (a *api) renewal(ctx context.Context, id int, method string, body any) (bool, error) {
	var service struct {
		ID      int   `json:"id"`
		Enabled *bool `json:"auto_renew"`
	}
	if err := a.request(ctx, method, fmt.Sprintf("services/%d", id), body, &service); err != nil {
		return false, err
	}
	if service.ID != id || service.Enabled == nil {
		return false, errResponse
	}
	return *service.Enabled, nil
}

func readRenew(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	enabled, err := meta.(*api).renewal(ctx, d.Get("service_id").(int), "GET", nil)
	if err != nil {
		return diag.FromErr(err)
	}
	if err := d.Set("enabled", enabled); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func setRenew(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	a := meta.(*api)
	id := d.Get("service_id").(int)
	wanted := d.Get("enabled").(bool)
	current, err := a.renewal(ctx, id, "GET", nil)
	if err != nil {
		return diag.FromErr(err)
	}
	if current != wanted {
		actual, err := a.renewal(ctx, id, "PUT", map[string]bool{"auto_renew": wanted})
		if err != nil {
			return diag.FromErr(err)
		}
		if actual != wanted {
			return diag.Errorf("service renewal setting did not change")
		}
	}
	d.SetId(strconv.Itoa(id))
	return nil
}
