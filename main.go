package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/plugin"
)

func main() {
	plugin.Serve(&plugin.ServeOpts{ProviderFunc: provider, ProviderAddr: "registry.terraform.io/casperlab/casperlab"})
}

type api struct {
	token  string
	client *http.Client
	writes sync.Mutex
}

func provider() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"token": {Type: schema.TypeString, Optional: true, Sensitive: true, DefaultFunc: schema.EnvDefaultFunc("CASPERLAB_API_TOKEN", nil), Description: "Personal API token. Prefer CASPERLAB_API_TOKEN."},
		},
		ConfigureContextFunc: func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
			token := d.Get("token").(string)
			if token == "" || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
				return nil, diag.FromErr(fmt.Errorf("set CASPERLAB_API_TOKEN to a valid personal token"))
			}
			return &api{token: token, client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
		},
		DataSourcesMap: map[string]*schema.Resource{
			"casperlab_vps":      inventory("vms", true, "ip_address"),
			"casperlab_services": inventory("services", true, "type", "expires_at"),
			"casperlab_domains":  inventory("domains", false, "expires_at"),
		},
		ResourcesMap: map[string]*schema.Resource{
			"casperlab_domain_nameservers":      portalResource("domain_nameservers"),
			"casperlab_domain_lock":             portalResource("domain_lock"),
			"casperlab_domain_privacy":          portalResource("domain_privacy"),
			"casperlab_domain_contact":          portalResource("domain_contact"),
			"casperlab_domain_dnssec":           portalResource("domain_dnssec"),
			"casperlab_domain_hosting":          portalResource("domain_hosting"),
			"casperlab_domain_forward":          portalResource("domain_forward"),
			"casperlab_domain_mail_forwards":    portalResource("domain_mail_forwards"),
			"casperlab_service_monitor":         portalResource("service_monitor"),
			"casperlab_dns_record":              dnsResource(),
			"casperlab_service_auto_renew":      renewResource(),
			"casperlab_vps":                     vpsResource(),
			"casperlab_snapshot":                snapshotResource(),
			"casperlab_backup_settings":         settingsResource("backup"),
			"casperlab_firewall":                settingsResource("firewall"),
			"casperlab_ssl_auto_renew":          settingsResource("ssl"),
			"casperlab_webhook":                 webhookResource(),
			"casperlab_disk":                    extraResource(true),
			"casperlab_system_disk":             vmOption("system_disk"),
			"casperlab_ipv4":                    extraResource(false),
			"casperlab_ipv6":                    vmOption("ipv6"),
			"casperlab_ptr":                     vmOption("ptr"),
			"casperlab_offsite":                 vmOption("offsite"),
			"casperlab_alerts":                  settingsResource("alerts"),
			"casperlab_vps_clone":               cloneResource(),
			"casperlab_image":                   imageResource(false),
			"casperlab_iso":                     imageResource(true),
			"casperlab_user_data":               cloudInitResource(),
			"casperlab_speed":                   speedResource(),
			"casperlab_hosting_domain":          hostingResource("domain"),
			"casperlab_hosting_alias":           hostingResource("alias"),
			"casperlab_hosting_ssl":             hostingResource("ssl"),
			"casperlab_hosting_git":             hostingResource("git"),
			"casperlab_hosting_plan":            hostingResource("plan"),
			"casperlab_hosting_addons":          hostingResource("addons"),
			"casperlab_hosting_php":             hostingResource("php"),
			"casperlab_hosting_php_settings":    hostingResource("php_settings"),
			"casperlab_hosting_web":             hostingResource("web"),
			"casperlab_hosting_redirect":        hostingResource("redirect"),
			"casperlab_hosting_stats":           hostingResource("stats"),
			"casperlab_hosting_ssh":             hostingResource("ssh"),
			"casperlab_hosting_mail_protection": hostingResource("mail_protection"),
			"casperlab_hosting_catchall":        hostingResource("catchall"),
			"casperlab_hosting_error_page":      hostingResource("error_page"),
			"casperlab_hosting_staging":         hostingResource("staging"),
			"casperlab_hosting_ftp":             hostingEntry("ftp"),
			"casperlab_hosting_http_auth":       hostingEntry("http_auth"),
			"casperlab_hosting_cron":            hostingEntry("cron"),
			"casperlab_hosting_ssh_key":         hostingEntry("ssh_key"),
		},
	}
}
