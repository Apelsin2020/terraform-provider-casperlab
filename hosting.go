package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

type hostingConfig struct {
	kind, get, put, method, remove string
	fields                         map[string]*schema.Schema
	keys                           []string
}

func (h *hostingConfig) add(key string, field *schema.Schema) {
	h.fields[key] = field
	h.keys = append(h.keys, key)
}
func hostingResource(kind string) *schema.Resource {
	h := &hostingConfig{kind: kind, method: "PUT", fields: map[string]*schema.Schema{"service_id": resourceID()}}
	text := func() *schema.Schema { return &schema.Schema{Type: schema.TypeString, Required: true} }
	flag := func() *schema.Schema { return &schema.Schema{Type: schema.TypeBool, Required: true} }
	number := func(min int) *schema.Schema {
		return &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(min)}
	}
	hostname := func() *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringMatch(regexp.MustCompile("^[a-z0-9][a-z0-9.-]*[a-z0-9]$"), "expected a lowercase hostname")}
	}
	if !slices.Contains([]string{"plan", "addons", "ssh"}, kind) {
		h.fields["domain"] = hostname()
	}
	const domain = "domains/{domain}"
	const mail = "mail/{domain}"
	switch kind {
	case "domain":
		h.get, h.put, h.method, h.remove = "domains", "domains", "POST", domain
		h.keys = []string{"domain"}
	case "alias":
		h.get, h.put, h.method, h.remove = "domains", domain+"/aliases", "POST", domain+"/aliases/{alias}"
		h.add("alias", hostname())
	case "ssl":
		h.get, h.put = "domains", domain+"/ssl"
		h.add("enabled", flag())
	case "git":
		h.get, h.put, h.remove = domain+"/git", domain+"/git", domain+"/git"
		h.add("repo_url", text())
		h.add("branch", text())
		h.add("composer", flag())
		h.fields["public_key"] = &schema.Schema{Type: schema.TypeString, Computed: true}
	case "plan":
		h.get, h.put, h.method = "plans", "plan", "POST"
		h.add("product_id", number(1))
	case "addons":
		h.get, h.put = "addons", "addons"
		for _, key := range []string{"disk", "sites", "mailboxes", "databases"} {
			h.add(key, number(0))
		}
	case "php":
		h.get, h.put = "domains", domain+"/php"
		h.add("template", text())
	case "php_settings":
		h.get, h.put = domain+"/php-settings", domain+"/php-settings"
		for _, key := range []string{"memory_limit_mb", "upload_max_mb", "max_execution_time", "max_input_vars"} {
			h.add(key, number(0))
		}
		h.add("display_errors", flag())
	case "web":
		h.get, h.put = domain+"/web", domain+"/web"
		h.add("ssl_force", flag())
		h.add("fastcgi_cache", flag())
		h.add("template", text())
	case "redirect":
		h.get, h.put = domain+"/web", domain+"/web"
		h.add("redirect", choice("none", "www", "bare", "url"))
		h.add("redirect_url", &schema.Schema{Type: schema.TypeString, Optional: true, Default: ""})
	case "stats":
		h.get, h.put = domain+"/web", domain+"/stats"
		h.add("enabled", flag())
	case "ssh":
		h.get, h.put = "ssh-keys", "ssh"
		h.add("console", flag())
	case "mail_protection":
		h.get, h.put = "mail", mail+"/protection"
		h.add("antispam", flag())
		h.add("antivirus", flag())
	case "catchall":
		h.get, h.put = "mail", mail+"/catchall"
		h.add("email", text())
	case "error_page":
		h.get, h.put = domain+"/error-pages", domain+"/error-pages"
		page := choice("404", "50x")
		page.ForceNew = true
		h.add("page", page)
		h.add("content", text())
	case "staging":
		h.get, h.put, h.method, h.remove = "stagings", domain+"/staging", "POST", "stagings/{id}"
		mode := choice("wordpress", "files")
		mode.ForceNew = true
		h.add("mode", mode)
		h.fields["status"] = &schema.Schema{Type: schema.TypeString, Computed: true}
	}
	del := detachOption
	if h.remove != "" {
		h.fields["allow_destroy"] = &schema.Schema{Type: schema.TypeBool, Optional: true, Default: false}
		del = h.destroy
	}
	return &schema.Resource{Schema: h.fields, CreateContext: h.write, UpdateContext: h.update, ReadContext: h.read, DeleteContext: del}
}

func (h *hostingConfig) path(d *schema.ResourceData, route string) string {
	for _, key := range []string{"domain", "alias"} {
		if strings.Contains(route, "{"+key+"}") {
			route = strings.ReplaceAll(route, "{"+key+"}", d.Get(key).(string))
		}
	}
	return fmt.Sprintf("hosting/%d/%s", d.Get("service_id"), strings.ReplaceAll(route, "{id}", d.Id()))
}

func (h *hostingConfig) update(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	for _, key := range h.keys {
		if d.HasChange(key) {
			return h.write(ctx, d, meta)
		}
	}
	return h.read(ctx, d, meta)
}

func (h *hostingConfig) write(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	a := meta.(*api)
	a.writes.Lock()
	defer a.writes.Unlock()
	body := map[string]any{}
	for _, k := range h.keys {
		body[k] = d.Get(k)
	}
	method := h.method
	if h.kind == "stats" && body["enabled"] == true {
		if password := os.Getenv("CASPERLAB_STATS_PASSWORD"); password != "" {
			body["password"] = password
		}
	}
	if h.kind == "ssl" || h.kind == "plan" {
		current, err := h.current(ctx, d, a)
		if err != nil {
			return diag.FromErr(err)
		}
		if current == nil {
			return diag.FromErr(errResponse)
		}
		if h.kind == "ssl" {
			if current["enabled"] == body["enabled"] {
				d.SetId(h.id(d))
				return nil
			}
			method = "DELETE"
			if body["enabled"] == true {
				method = "POST"
			}
			body = nil
		} else if current["product_id"] == float64(body["product_id"].(int)) {
			d.SetId(h.id(d))
			return nil
		}
	}
	if h.kind == "redirect" && body["redirect"] != "url" {
		if body["redirect_url"] != "" {
			return diag.Errorf("redirect_url requires redirect=url")
		}
		delete(body, "redirect_url")
	}
	if h.kind == "php_settings" {
		for k, v := range body {
			if v == 0 {
				body[k] = nil
			}
		}
	}
	var result struct{ ID int }
	if err := a.request(ctx, method, h.path(d, h.put), body, &result); err != nil {
		return diag.FromErr(err)
	}
	if h.kind == "staging" {
		if result.ID < 1 {
			return diag.FromErr(errResponse)
		}
		d.SetId(strconv.Itoa(result.ID))
	} else {
		d.SetId(h.id(d))
	}
	return h.read(ctx, d, meta)
}

func (h *hostingConfig) id(d *schema.ResourceData) string {
	id := h.path(d, h.put)
	for _, key := range []string{"domain", "alias", "page"} {
		if h.fields[key] != nil && !strings.Contains(h.put, "{"+key+"}") {
			id += "/" + d.Get(key).(string)
		}
	}
	return id
}

func (h *hostingConfig) destroy(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	if !d.Get("allow_destroy").(bool) {
		return diag.Errorf("apply allow_destroy=true separately before deleting this hosting resource")
	}
	a := meta.(*api)
	a.writes.Lock()
	defer a.writes.Unlock()
	var result any
	if err := a.request(ctx, "DELETE", h.path(d, h.remove), nil, &result); err != nil {
		return diag.FromErr(err)
	}
	d.SetId("")
	return nil
}

func (h *hostingConfig) read(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	row, err := h.current(ctx, d, meta.(*api))
	if err != nil {
		return diag.FromErr(err)
	}
	if row == nil {
		if h.remove == "" {
			return diag.FromErr(errResponse)
		}
		d.SetId("")
		return nil
	}
	for key, value := range row {
		if !slices.Contains(h.keys, key) && key != "status" && key != "public_key" {
			continue
		}
		if h.fields[key] == nil || h.fields[key].ForceNew {
			continue
		}
		if err := d.Set(key, value); err != nil {
			return diag.FromErr(err)
		}
	}
	for _, key := range h.keys {
		if !h.fields[key].ForceNew && row[key] == nil {
			return diag.FromErr(errResponse)
		}
	}
	return nil
}

func (h *hostingConfig) current(ctx context.Context, d *schema.ResourceData, a *api) (map[string]any, error) {
	path := h.path(d, h.get)
	if h.get == "domains" || h.get == "mail" {
		var rows []map[string]any
		if err := a.request(ctx, "GET", path, nil, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, errResponse
		}
		for _, row := range rows {
			if row["domain"] != d.Get("domain") {
				continue
			}
			switch h.kind {
			case "alias":
				aliases, ok := row["aliases"].([]any)
				if !ok {
					return nil, errResponse
				}
				if !slices.Contains(aliases, d.Get("alias")) {
					return nil, nil
				}
			case "ssl":
				row["enabled"] = row["letsencrypt"]
			case "php":
				row["template"] = row["php"]
			case "catchall":
				row["email"] = row["catchall"]
				if row["email"] == nil {
					row["email"] = ""
				}
			}
			return row, nil
		}
		return nil, nil
	}
	var row map[string]any
	if err := a.request(ctx, "GET", path, nil, &row); err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errResponse
	}
	switch h.kind {
	case "git":
		git, ok := row["git"]
		if !ok {
			return nil, errResponse
		}
		if git == nil {
			return nil, nil
		}
		row, ok = git.(map[string]any)
		if !ok {
			return nil, errResponse
		}
	case "plan":
		row["product_id"] = row["current_product_id"]
	case "stats":
		row["enabled"] = row["stats"]
	case "redirect":
		row["redirect_url"] = ""
		if row["redirect_mode"] == "url" {
			row["redirect_url"] = row["redirect"]
		}
		row["redirect"] = row["redirect_mode"]
	case "php_settings":
		saved, ok := row["saved"].(map[string]any)
		if !ok {
			return nil, errResponse
		}
		row = saved
		for _, key := range h.keys {
			if row[key] == nil {
				row[key] = 0
				if key == "display_errors" {
					row[key] = false
				}
			}
		}
	case "error_page":
		pages, ok := row["pages"].(map[string]any)
		if !ok {
			return nil, errResponse
		}
		row["content"] = pages[d.Get("page").(string)]
		if row["content"] == nil {
			row["content"] = ""
		}
	case "addons", "staging":
		items, ok := row["items"].([]any)
		if !ok {
			return nil, errResponse
		}
		for _, v := range items {
			item, ok := v.(map[string]any)
			if !ok {
				return nil, errResponse
			}
			if h.kind == "staging" {
				if fmt.Sprint(item["id"]) == d.Id() {
					return item, nil
				}
			} else {
				row[fmt.Sprint(item["kind"])] = item["qty"]
			}
		}
		if h.kind == "staging" {
			return nil, nil
		}
	}
	return row, nil
}
