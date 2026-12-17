package main

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"strconv"
)

type endpoint struct {
	ID          int
	URL         string
	Description string
	Enabled     bool
	Events      []string
}

func webhookResource() *schema.Resource {
	save := func(d *schema.ResourceData, e endpoint) diag.Diagnostics {
		if e.ID < 1 || e.URL == "" || (d.Id() != "" && d.Id() != strconv.Itoa(e.ID)) {
			return diag.FromErr(errResponse)
		}
		d.SetId(strconv.Itoa(e.ID))
		for k, v := range map[string]any{"url": e.URL, "enabled": e.Enabled, "events": e.Events, "description": e.Description} {
			if err := d.Set(k, v); err != nil {
				return diag.FromErr(err)
			}
		}
		return nil
	}
	put := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		method, path := "POST", "webhooks"
		if d.Id() != "" {
			method, path = "PUT", "webhooks/"+d.Id()
		}
		body := map[string]any{"url": d.Get("url"), "enabled": d.Get("enabled"), "description": d.Get("description"), "events": d.Get("events").(*schema.Set).List()}
		var response struct{ Endpoint endpoint }
		if err := meta.(*api).request(ctx, method, path, body, &response); err != nil {
			return diag.FromErr(err)
		}
		return save(d, response.Endpoint)
	}
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"url":         {Type: schema.TypeString, Required: true, Sensitive: true, ValidateFunc: validation.IsURLWithHTTPS},
			"events":      {Type: schema.TypeSet, Required: true, MinItems: 1, Elem: &schema.Schema{Type: schema.TypeString}},
			"description": {Type: schema.TypeString, Optional: true},
			"enabled":     {Type: schema.TypeBool, Required: true},
		},
		CreateContext: put, UpdateContext: put,
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var response struct{ Endpoints []endpoint }
			if err := meta.(*api).request(ctx, "GET", "webhooks", nil, &response); err != nil {
				return diag.FromErr(err)
			}
			if response.Endpoints == nil {
				return diag.FromErr(errResponse)
			}
			for _, e := range response.Endpoints {
				if strconv.Itoa(e.ID) == d.Id() {
					return save(d, e)
				}
			}
			d.SetId("")
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			var result any
			if err := meta.(*api).request(ctx, "DELETE", fmt.Sprintf("webhooks/%s", d.Id()), nil, &result); err != nil {
				return diag.FromErr(err)
			}
			d.SetId("")
			return nil
		},
	}
}
