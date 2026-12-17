package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

type record struct {
	Type    string `json:"type"`
	Name    string `json:"subdomain"`
	Content string `json:"content"`
	TTL     int    `json:"ttl,omitempty"`
}
type zone struct {
	Records  []record `json:"records"`
	Editable bool     `json:"ttl_editable"`
}

var subdomain = regexp.MustCompile(`^(@|\*|(?:\*\.)?[a-z0-9_](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9_](?:[a-z0-9-]{0,61}[a-z0-9])?)*)$`)
var host = regexp.MustCompile(`^([a-z0-9_](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}\.?$`)
var whitespace = regexp.MustCompile(`\s+`)

func (r record) validate() error {
	if !subdomain.MatchString(r.Name) || len(r.Name) > 255 {
		return errors.New("use a lowercase relative subdomain, @ or *")
	}
	switch r.Type {
	case "A", "AAAA":
		addr, err := netip.ParseAddr(r.Content)
		if err != nil || addr.Zone() != "" || addr.Is4() != (r.Type == "A") {
			return fmt.Errorf("invalid %s address", r.Type)
		}
	case "CNAME":
		if !host.MatchString(strings.ToLower(r.Content)) || len(strings.TrimSuffix(r.Content, ".")) > 253 {
			return errors.New("invalid CNAME target")
		}
	case "TXT":
		if r.Content == "" || len([]rune(r.Content)) > 4096 || whitespace.ReplaceAllString(strings.TrimSpace(r.Content), " ") != r.Content {
			return errors.New("TXT must have 1–4096 characters and single spaces without surrounding whitespace")
		}
	default:
		return errors.New("unsupported record type")
	}
	return nil
}

func (r record) key() string {
	switch r.Type {
	case "CNAME":
		return strings.ToLower(strings.TrimSuffix(r.Content, "."))
	case "A", "AAAA":
		if addr, err := netip.ParseAddr(r.Content); err == nil {
			return addr.String()
		}
	}
	return r.Content
}

func (z zone) find(want record) (record, bool) {
	for _, r := range z.Records {
		if r.Type == want.Type && r.Name == want.Name && r.key() == want.key() {
			return r, true
		}
	}
	return record{}, false
}

func dnsResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"domain_id": {Type: schema.TypeInt, Required: true, ForceNew: true, ValidateFunc: validation.IntAtLeast(1)},
			"type":      {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringInSlice([]string{"A", "AAAA", "CNAME", "TXT"}, false)},
			"subdomain": {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringMatch(subdomain, "use a lowercase relative subdomain, @ or *")},
			"content":   {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringIsNotEmpty},
			"ttl":       {Type: schema.TypeInt, Optional: true, Computed: true, ValidateFunc: validation.IntBetween(60, 604800)},
		},
		CustomizeDiff: func(ctx context.Context, d *schema.ResourceDiff, meta any) error {
			for _, key := range []string{"type", "subdomain", "content"} {
				if !d.NewValueKnown(key) {
					return nil
				}
			}
			return desired(d).validate()
		},
		CreateContext: changeDNS("POST"), ReadContext: readDNS, UpdateContext: changeDNS("PUT"), DeleteContext: changeDNS("DELETE"),
		Importer: &schema.ResourceImporter{StateContext: importDNS},
	}
}

func desired(d interface{ Get(string) any }) record {
	return record{d.Get("type").(string), d.Get("subdomain").(string), d.Get("content").(string), d.Get("ttl").(int)}
}

func identity(domain int, r record) string {
	return fmt.Sprintf("%d/%s/%s/%s", domain, r.Type, r.Name, r.Content)
}

func parseID(s string) (int, record, error) {
	parts := strings.SplitN(s, "/", 4)
	if len(parts) != 4 {
		return 0, record{}, errors.New("expected domain_id/type/subdomain/content")
	}
	domain, err := strconv.Atoi(parts[0])
	if err != nil || domain < 1 {
		return 0, record{}, errors.New("invalid domain ID")
	}
	r := record{Type: parts[1], Name: parts[2], Content: parts[3]}
	return domain, r, r.validate()
}

func importDNS(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	domain, r, err := parseID(d.Id())
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]any{"domain_id": domain, "type": r.Type, "subdomain": r.Name, "content": r.Content} {
		if err := d.Set(key, value); err != nil {
			return nil, err
		}
	}
	return []*schema.ResourceData{d}, nil
}

func zonePath(domain int) string { return fmt.Sprintf("domains/%d/dns", domain) }

func (a *api) zone(ctx context.Context, domain int) (zone, error) {
	var z zone
	if err := a.request(ctx, "GET", zonePath(domain), nil, &z); err != nil {
		return z, err
	}
	if z.Records == nil {
		return z, errResponse
	}
	for _, r := range z.Records {
		if r.Type == "" || r.Name == "" || r.Content == "" {
			return z, errResponse
		}
	}
	return z, nil
}

func readDNS(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	domain := d.Get("domain_id").(int)
	z, err := meta.(*api).zone(ctx, domain)
	if err != nil {
		return diag.FromErr(err)
	}
	r, found := z.find(desired(d))
	if !found {
		d.SetId("")
		return nil
	}
	if z.Editable {
		if err := d.Set("ttl", r.TTL); err != nil {
			return diag.FromErr(err)
		}
	}
	return nil
}

func changeDNS(method string) func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
		a := meta.(*api)
		// The API replaces records by their current values. Serialize writes in this provider process.
		a.writes.Lock()
		defer a.writes.Unlock()
		domain := d.Get("domain_id").(int)
		want := desired(d)
		if err := want.validate(); err != nil {
			return diag.FromErr(err)
		}
		z, err := a.zone(ctx, domain)
		if err != nil {
			return diag.FromErr(err)
		}
		var old *record
		if method != "POST" {
			prevDomain, prev, err := parseID(d.Id())
			if err != nil || prevDomain != domain {
				return diag.Errorf("invalid DNS record identity")
			}
			actual, ok := z.find(prev)
			if !ok {
				if method == "DELETE" {
					d.SetId("")
					return nil
				}
				return diag.Errorf("previous DNS record is missing; refresh the plan")
			}
			// The API requires the exact spelling from the zone, even for equivalent IPv6 addresses.
			old = &actual
		} else if _, found := z.find(want); found {
			return diag.Errorf("record already exists; import it first")
		}
		var payload any
		if method == "DELETE" {
			old.TTL = 0
			payload = old
		} else {
			if want.TTL != 0 && !z.Editable {
				return diag.Errorf("this DNS zone does not allow custom TTL")
			}
			payload = struct {
				record
				Old *record `json:"old,omitempty"`
			}{want, old}
		}
		var result struct {
			Message string `json:"message"`
		}
		if err := a.request(ctx, method, zonePath(domain), payload, &result); err != nil {
			return diag.FromErr(err)
		}
		if method == "DELETE" {
			d.SetId("")
			return nil
		}
		d.SetId(identity(domain, want))
		if z.Editable {
			after, err := a.zone(ctx, domain)
			if err != nil {
				return diag.FromErr(err)
			}
			actual, ok := after.find(want)
			if !ok {
				return diag.Errorf("DNS change accepted but record not visible yet; refresh before retrying")
			}
			if err := d.Set("ttl", actual.TTL); err != nil {
				return diag.FromErr(err)
			}
		}
		return nil
	}
}
