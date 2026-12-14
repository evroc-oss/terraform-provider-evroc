// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 evroc

package provider

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/evroc-oss/evroc-go-sdk/loadbalancer"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

func resourceLBTLSRoute() *schema.Resource {
	return &schema.Resource{
		Description: "Provides an evroc load balancer TLS route resource. A TLS route matches the server name (SNI) a client sends and passes the encrypted connection through to a backend service, which terminates TLS itself.",

		CreateContext: resourceLBTLSRouteCreate,
		ReadContext:   resourceLBTLSRouteRead,
		UpdateContext: resourceLBTLSRouteUpdate,
		DeleteContext: resourceLBTLSRouteDelete,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "Name of the TLS route. Must be unique within the project.",
			},
			"project": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Project this resource belongs to. Defaults to the provider project.",
			},
			"region": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Region where the TLS route is created. Defaults to provider region.",
			},
			"hostnames": {
				Type:        schema.TypeSet,
				Required:    true,
				MinItems:    1,
				Description: "Hostnames to match against the TLS server name (SNI) sent by the client, including optional leading *. wildcards. An exact hostname takes precedence over a wildcard.",
				Elem: &schema.Schema{
					Type:             schema.TypeString,
					ValidateDiagFunc: validation.ToDiagFunc(validation.StringMatch(regexp.MustCompile(`^(\*\.)?[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`), "must be a lowercase DNS hostname with an optional leading *. wildcard")),
				},
			},
			"backend_service_ref": {
				Type:             schema.TypeString,
				Required:         true,
				DiffSuppressFunc: suppressFQIDDiff,
				ValidateDiagFunc: validateFQID("loadbalancer", "backendServices"),
				Description:      "Fully qualified reference to the backend service that receives the connections (e.g., evroc_lb_backend_service.my_svc.fqid).",
			},
			"user_labels": {
				Type:        schema.TypeMap,
				Optional:    true,
				Description: "User-defined labels (key/value pairs) for organizing and selecting resources.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			// Computed fields
			"route_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Unique identifier (UUID) of the TLS route.",
			},
			"system_labels": {
				Type:        schema.TypeMap,
				Computed:    true,
				Description: "System-managed labels automatically set by evroc (read-only).",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"created_at": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Timestamp when the TLS route was created (RFC3339 format).",
			},
			"fqid": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Fully qualified resource ID (FQID). Use this to reference this resource from a TLS listener.",
			},
		},
	}
}

func expandTLSRouteHostnames(d *schema.ResourceData) []string {
	set := d.Get("hostnames").(*schema.Set).List()
	hostnames := make([]string, 0, len(set))
	for _, host := range set {
		hostnames = append(hostnames, host.(string))
	}
	return hostnames
}

func resourceLBTLSRouteCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	name := d.Get("name").(string)

	builder := loadbalancer.NewTLSRouteBuilder(name).
		WithHostnames(expandTLSRouteHostnames(d)...).
		WithBackendServiceRef(d.Get("backend_service_ref").(string))
	if labels, ok := d.GetOk("user_labels"); ok {
		userLabels := make(map[string]string)
		for k, v := range labels.(map[string]interface{}) {
			userLabels[k] = v.(string)
		}
		builder = builder.WithLabels(userLabels)
	}

	route, err := client.LoadBalancer().TLSRoutes().Create(ctx, builder.Build())
	if err != nil {
		return diag.Errorf("error creating TLS route %s: %s", name, err)
	}

	d.SetId(route.Metadata.Id)
	d.Set("project", resolveProject(d, config))

	return resourceLBTLSRouteRead(ctx, d, meta)
}

func resourceLBTLSRouteRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)
	var diags diag.Diagnostics

	client, clientDiags := resolveClient(d, config)
	if clientDiags.HasError() {
		return clientDiags
	}

	route, err := client.LoadBalancer().TLSRoutes().Get(ctx, d.Id())
	if err != nil {
		if isNotFoundError(err) {
			d.SetId("")
			return nil
		}
		return diag.Errorf("error reading TLS route: %s", err)
	}

	diags = setDiag(d, "name", route.Metadata.Id, diags)
	diags = setDiag(d, "project", resolveProject(d, config), diags)
	diags = setDiag(d, "region", derefString(route.Metadata.Region), diags)
	diags = setDiag(d, "route_id", route.Metadata.Uid.String(), diags)
	diags = setDiag(d, "created_at", route.Metadata.CreationTimestamp.Format(time.RFC3339), diags)
	diags = setDiag(d, "hostnames", route.Spec.Hostnames, diags)
	diags = setDiag(d, "backend_service_ref", route.Spec.BackendServiceRef, diags)

	if route.Metadata.UserLabels != nil && len(*route.Metadata.UserLabels) > 0 {
		diags = setDiag(d, "user_labels", flattenLabels(route.Metadata.UserLabels), diags)
	}

	diags = setDiag(d, "system_labels", flattenLabels(route.Metadata.SystemLabels), diags)
	diags = setDiag(d, "fqid", client.LoadBalancer().TLSRouteRef(route.Metadata.Id), diags)

	return diags
}

func resourceLBTLSRouteUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	lbClient := client.LoadBalancer()

	// GET-then-PATCH: a concurrent write (e.g. the controller updating status)
	// invalidates the fetched resourceVersion and the PATCH fails with 409.
	err := retryOnConflict(ctx, d.Timeout(schema.TimeoutUpdate), func() error {
		route, err := lbClient.TLSRoutes().Get(ctx, d.Id())
		if err != nil {
			return fmt.Errorf("error reading TLS route %s: %w", d.Id(), err)
		}

		// JSON Merge Patch preserves omitted map keys. Delete old labels explicitly
		// so the configured map owns the complete set, including partial removals.
		labels := make(map[string]interface{})
		if route.Metadata.UserLabels != nil {
			for key := range *route.Metadata.UserLabels {
				labels[key] = nil
			}
		}
		for key, value := range d.Get("user_labels").(map[string]interface{}) {
			labels[key] = value
		}
		patch := map[string]interface{}{
			"metadata": map[string]interface{}{"resourceVersion": route.Metadata.ResourceVersion, "userLabels": labels},
			"spec":     map[string]interface{}{"hostnames": expandTLSRouteHostnames(d), "backendServiceRef": d.Get("backend_service_ref").(string)},
		}
		if _, err := lbClient.TLSRoutes().Patch(ctx, d.Id(), patch); err != nil {
			return fmt.Errorf("error updating TLS route %s: %w", d.Id(), err)
		}
		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	return resourceLBTLSRouteRead(ctx, d, meta)
}

func resourceLBTLSRouteDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	err := client.LoadBalancer().TLSRoutes().Delete(ctx, d.Id())
	if err != nil {
		if !isNotFoundError(err) {
			return diag.Errorf("error deleting TLS route %s: %s", d.Id(), err)
		}
		d.SetId("")
		return nil
	}

	timeout := d.Timeout(schema.TimeoutDelete)
	if err := client.LoadBalancer().TLSRoutes().WaitForDeleted(ctx, d.Id(), timeout); err != nil {
		return diag.Errorf("error waiting for TLS route %s to be deleted: %s", d.Id(), err)
	}

	d.SetId("")
	return nil
}
