package main

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

type item struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	IP      string `json:"ip_address"`
	Type    string `json:"type"`
	Expires string `json:"expires_at"`
}

func (a *api) inventory(ctx context.Context, path string, paged bool) ([]item, error) {
	var rows []item
	if !paged {
		if err := a.request(ctx, "GET", path, nil, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, errResponse
		}
		return rows, nil
	}
	for page := 1; ; page++ {
		var data struct {
			Current int    `json:"current_page"`
			Last    int    `json:"last_page"`
			Rows    []item `json:"data"`
		}
		if err := a.request(ctx, "GET", fmt.Sprintf("%s?page=%d", path, page), nil, &data); err != nil {
			return nil, err
		}
		if data.Current != page || data.Last < 1 || data.Rows == nil || (len(data.Rows) == 0 && page < data.Last) {
			return nil, errResponse
		}
		rows = append(rows, data.Rows...)
		if page >= data.Last {
			return rows, nil
		}
	}
}

func inventory(path string, paged bool, extras ...string) *schema.Resource {
	fields := map[string]*schema.Schema{"id": {Type: schema.TypeInt, Computed: true}}
	for _, key := range append([]string{"name", "status"}, extras...) {
		fields[key] = &schema.Schema{Type: schema.TypeString, Computed: true}
	}
	return &schema.Resource{
		Schema: map[string]*schema.Schema{"items": {Type: schema.TypeList, Computed: true, Elem: &schema.Resource{Schema: fields}}},
		ReadContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			rows, err := meta.(*api).inventory(ctx, path, paged)
			if err != nil {
				return diag.FromErr(err)
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
			items := make([]map[string]any, 0, len(rows))
			for i, r := range rows {
				if r.ID < 1 || (i > 0 && rows[i-1].ID == r.ID) {
					return diag.FromErr(errResponse)
				}
				entry := map[string]any{"id": r.ID, "name": r.Name, "status": r.Status}
				for _, key := range extras {
					switch key {
					case "type":
						entry[key] = r.Type
					case "expires_at":
						entry[key] = r.Expires
					case "ip_address":
						entry[key] = r.IP
					}
				}
				items = append(items, entry)
			}
			if err := d.Set("items", items); err != nil {
				return diag.FromErr(err)
			}
			d.SetId(path)
			return nil
		},
	}
}
