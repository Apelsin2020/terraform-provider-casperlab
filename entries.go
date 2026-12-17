package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var entryName = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_.@+-]*$")
var jobNumber = regexp.MustCompile("^[0-9]{1,6}$")

// Hestia assigns cron numbers. Look them up by exact schedule and command
// before deletion, because numbers can be reused after another job is removed.
func hostingEntry(kind string) *schema.Resource {
	fields := map[string]*schema.Schema{"service_id": resourceID(), "allow_destroy": {Type: schema.TypeBool, Optional: true, Default: false}}
	add := func(key string) {
		fields[key] = &schema.Schema{Type: schema.TypeString, Required: true, ForceNew: true, ValidateFunc: validation.StringIsNotEmpty}
	}
	cronFields := []string{"min", "hour", "day", "month", "wday", "command"}
	switch kind {
	case "cron":
		for _, key := range cronFields {
			add(key)
		}
		fields["command"].Sensitive = true
	case "ssh_key":
		add("key")
		fields["key"].ValidateFunc = validation.StringMatch(regexp.MustCompile("^[^ ]+ [^ ]+ [a-zA-Z0-9_][a-zA-Z0-9_.@+-]{0,99}$"), "use a public OpenSSH key with a unique single-word comment")
	default:
		add("domain")
		add("username")
		for _, key := range []string{"domain", "username"} {
			fields[key].ValidateFunc = validation.StringMatch(entryName, "invalid name")
		}
		if kind == "ftp" {
			fields["path"] = &schema.Schema{Type: schema.TypeString, Optional: true, ForceNew: true}
		}
	}
	route := func(d *schema.ResourceData) string {
		base := fmt.Sprintf("hosting/%d/", d.Get("service_id"))
		switch kind {
		case "cron":
			return base + "cron"
		case "ssh_key":
			return base + "ssh-keys"
		case "ftp":
			return base + "domains/" + d.Get("domain").(string) + "/ftp"
		default:
			return base + "domains/" + d.Get("domain").(string) + "/httpauth"
		}
	}
	find := func(ctx context.Context, d *schema.ResourceData, a *api) (string, error) {
		path := route(d)
		switch kind {
		case "cron":
			var jobs []map[string]any
			if err := a.request(ctx, "GET", path, nil, &jobs); err != nil {
				return "", err
			}
			if jobs == nil {
				return "", errResponse
			}
			id := ""
			for _, job := range jobs {
				matches := true
				for _, key := range cronFields {
					if fmt.Sprint(job[key]) != d.Get(key) {
						matches = false
						break
					}
				}
				if matches {
					if id != "" {
						return "", fmt.Errorf("multiple matching jobs, refusing ambiguous operation")
					}
					id = fmt.Sprint(job["job"])
					if !jobNumber.MatchString(id) {
						return "", errResponse
					}
				}
			}
			return id, nil
		case "ssh_key":
			var data struct{ Keys []struct{ ID string } }
			if err := a.request(ctx, "GET", path, nil, &data); err != nil {
				return "", err
			}
			if data.Keys == nil {
				return "", errResponse
			}
			parts := strings.Fields(d.Get("key").(string))
			if len(parts) != 3 {
				return "", errResponse
			}
			for _, k := range data.Keys {
				if k.ID == parts[2] {
					return k.ID, nil
				}
			}
		case "ftp":
			var rows []struct {
				Domain string
				Users  []string `json:"ftp_users"`
			}
			if err := a.request(ctx, "GET", fmt.Sprintf("hosting/%d/domains", d.Get("service_id")), nil, &rows); err != nil {
				return "", err
			}
			if rows == nil {
				return "", errResponse
			}
			for _, row := range rows {
				if row.Domain == d.Get("domain") && slices.Contains(row.Users, d.Id()) {
					return d.Id(), nil
				}
			}
		case "http_auth":
			var data struct {
				Users []string `json:"auth_users"`
			}
			if err := a.request(ctx, "GET", strings.TrimSuffix(path, "httpauth")+"web", nil, &data); err != nil {
				return "", err
			}
			if data.Users == nil {
				return "", errResponse
			}
			user := d.Get("username").(string)
			if slices.Contains(data.Users, user) {
				return user, nil
			}
		}
		return "", nil
	}
	read := func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		id, err := find(ctx, d, meta.(*api))
		if err != nil {
			return diag.FromErr(err)
		}
		d.SetId(id)
		return nil
	}
	return &schema.Resource{Schema: fields, ReadContext: read, UpdateContext: read,
		CreateContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			a := meta.(*api)
			a.writes.Lock()
			defer a.writes.Unlock()
			body := map[string]any{}
			switch kind {
			case "cron", "ssh_key":
				id, err := find(ctx, d, a)
				if err != nil {
					return diag.FromErr(err)
				}
				if id != "" {
					return diag.Errorf("matching entry already exists")
				}
				if kind == "cron" {
					for _, key := range cronFields {
						body[key] = d.Get(key)
					}
				} else {
					body["key"] = d.Get("key")
				}
			default:
				password := os.Getenv("CASPERLAB_" + strings.ToUpper(kind) + "_PASSWORD")
				if password == "" {
					return diag.Errorf("supply the hosting entry password through the environment")
				}
				body["password"] = password
				if kind == "ftp" {
					body["username"] = d.Get("username")
					body["path"] = d.Get("path")
				} else {
					body["user"] = d.Get("username")
				}
			}
			var result struct {
				User string `json:"ftp_user"`
			}
			if err := a.request(ctx, "POST", route(d), body, &result); err != nil {
				return diag.FromErr(err)
			}
			if kind == "ftp" {
				if !entryName.MatchString(result.User) {
					return diag.FromErr(errResponse)
				}
				d.SetId(result.User)
				return nil
			}
			if kind == "http_auth" {
				d.SetId(d.Get("username").(string))
				return nil
			}
			id, err := find(ctx, d, a)
			if err != nil {
				return diag.FromErr(err)
			}
			if id == "" {
				return diag.Errorf("entry submitted but not identifiable, check hosting before retrying")
			}
			d.SetId(id)
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
			if !d.Get("allow_destroy").(bool) {
				return diag.Errorf("apply allow_destroy=true separately before deleting this entry")
			}
			a := meta.(*api)
			a.writes.Lock()
			defer a.writes.Unlock()
			id, err := find(ctx, d, a)
			if err != nil {
				return diag.FromErr(err)
			}
			if id != "" {
				if !entryName.MatchString(id) {
					return diag.FromErr(errResponse)
				}
				var response any
				if err := a.request(ctx, "DELETE", route(d)+"/"+id, nil, &response); err != nil {
					return diag.FromErr(err)
				}
			}
			d.SetId("")
			return nil
		}}
}
