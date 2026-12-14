// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 evroc

package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/evroc-oss/evroc-go-sdk/loadbalancer"
	lbtypes "github.com/evroc-oss/evroc-go-sdk/types/loadbalancer"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const (
	loadBalancerVPCRefKey         = "vpc_ref"
	loadBalancerSubnetKey         = "subnet"
	loadBalancerZoneKey           = "zone"
	loadBalancerSubnetRefKey      = "subnet_ref"
	loadBalancerCertificateRefKey = "certificate_ref"
)

func loadbalancerListenerResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Name for this listener (e.g., 'web', 'api'). Must be unique per load balancer.",
			},
			"protocol": {
				Type:             schema.TypeString,
				Required:         true,
				Description:      "Listener protocol: TCP, HTTP, HTTPS, or TLS. HTTPS terminates TLS using the configured certificate. TLS passes the encrypted connection through to the backend selected by server name (SNI).",
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{string(lbtypes.TCP), string(lbtypes.HTTP), string(lbtypes.HTTPS), string(lbtypes.TLS)}, false)),
			},
			"port": {
				Type:             schema.TypeInt,
				Required:         true,
				ValidateDiagFunc: validatePort(),
				Description:      "Frontend port that the load balancer listens on.",
			},
			"route_refs": {
				Type:        schema.TypeSet,
				Required:    true,
				Description: "Route references: L4 routes for TCP, HTTP routes for HTTP and HTTPS, or TLS routes for TLS. Routes must be in the same project and region.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"tls": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    1,
				Description: "TLS termination settings. Required for HTTPS and forbidden for TCP, HTTP, and TLS.",
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					loadBalancerCertificateRefKey: {
						Type:             schema.TypeString,
						Required:         true,
						DiffSuppressFunc: suppressFQIDDiff,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringIsNotWhiteSpace),
						Description:      "Reference to a ready load balancer certificate in the same project and region.",
					},
				}},
			},
		},
	}
}

func resourceLoadBalancer() *schema.Resource {
	return &schema.Resource{
		Description:   "Provides an evroc load balancer with TCP, HTTP, HTTPS, and TLS listeners for distributing traffic across backend services.",
		CustomizeDiff: validateLoadBalancerListeners,

		CreateContext: resourceLoadBalancerCreate,
		ReadContext:   resourceLoadBalancerRead,
		UpdateContext: resourceLoadBalancerUpdate,
		DeleteContext: resourceLoadBalancerDelete,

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
				Description: "Name of the load balancer. Must be unique within the project.",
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
				ForceNew:    true,
				Computed:    true,
				Description: "Region where the load balancer is created. Defaults to provider region.",
			},
			"public_ip_ref": {
				Type:             schema.TypeString,
				Required:         true,
				ForceNew:         true,
				DiffSuppressFunc: suppressFQIDDiff,
				Description:      "Fully qualified reference to the public IP for the load balancer (e.g., evroc_public_ip.my_ip.fqid).",
			},
			"backend_network": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    1,
				ForceNew:    true,
				Description: "VPC and subnets for reaching backend VMs. If omitted, the load balancer attaches to the default VPC in every zone. When specified, the load balancer deploys only to the zones with a configured subnet.",
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					loadBalancerVPCRefKey: {
						Type:             schema.TypeString,
						Required:         true,
						ForceNew:         true,
						DiffSuppressFunc: suppressFQIDDiff,
						ValidateDiagFunc: validation.ToDiagFunc(validation.StringIsNotWhiteSpace),
						Description:      "Fully qualified reference to the VPC containing the backend VMs.",
					},
					loadBalancerSubnetKey: {
						Type:        schema.TypeSet,
						Required:    true,
						MinItems:    1,
						ForceNew:    true,
						Description: "Subnets to attach to in the selected VPC, with one subnet per deployment zone.",
						Elem: &schema.Resource{Schema: map[string]*schema.Schema{
							loadBalancerZoneKey: {
								Type:             schema.TypeString,
								Required:         true,
								ForceNew:         true,
								ValidateDiagFunc: validateZone(),
								Description:      "Zone to deploy to: a, b, or c.",
							},
							loadBalancerSubnetRefKey: {
								Type:             schema.TypeString,
								Required:         true,
								ForceNew:         true,
								DiffSuppressFunc: suppressFQIDDiff,
								ValidateDiagFunc: validation.ToDiagFunc(validation.StringIsNotWhiteSpace),
								Description:      "Fully qualified reference to the subnet in this zone.",
							},
						}},
					},
				}},
			},
			"listener": {
				Type:        schema.TypeSet,
				Required:    true,
				MinItems:    1,
				Description: "List of listeners (port mappings) for the load balancer.",
				Set:         schema.HashResource(loadbalancerListenerResource()),
				Elem:        loadbalancerListenerResource(),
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
			"lb_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Unique identifier (UUID) of the load balancer.",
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
				Description: "Timestamp when the load balancer was created (RFC3339 format).",
			},
			"fqid": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Fully qualified resource ID (FQID). Use this to reference this resource from other resources.",
			},
			"public_ipv4_address": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Assigned public IPv4 address of the load balancer.",
			},
		},
	}
}

func resourceLoadBalancerCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	name := d.Get("name").(string)
	publicIPRef := d.Get("public_ip_ref").(string)
	listeners := expandLoadBalancerListeners(d.Get("listener").(*schema.Set))

	var userLabels map[string]string
	if labels, ok := d.GetOk("user_labels"); ok {
		userLabels = make(map[string]string)
		for k, v := range labels.(map[string]interface{}) {
			userLabels[k] = v.(string)
		}
	}

	builder := loadbalancer.NewLoadBalancerBuilder(name).
		WithPublicIPRef(publicIPRef)

	if len(userLabels) > 0 {
		builder = builder.WithLabels(userLabels)
	}

	for _, l := range listeners {
		builder = builder.WithListener(l)
	}

	request := builder.Build()
	request.Spec.BackendNetwork = expandLoadBalancerBackendNetwork(d.Get("backend_network").([]interface{}))
	lb, err := client.LoadBalancer().LoadBalancers().Create(ctx, request)
	if err != nil {
		return diag.Errorf("error creating load balancer %s: %s", name, err)
	}

	d.SetId(lb.Metadata.Id)
	d.Set("project", resolveProject(d, config))

	timeout := d.Timeout(schema.TimeoutCreate)
	readyLB, err := client.LoadBalancer().LoadBalancers().WaitForReady(ctx, name, timeout)
	if err != nil {
		return diag.Errorf("error waiting for load balancer %s to be ready: %s", name, err)
	}

	d.SetId(readyLB.Metadata.Id)

	return resourceLoadBalancerRead(ctx, d, meta)
}

func resourceLoadBalancerRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)
	var diags diag.Diagnostics

	client, clientDiags := resolveClient(d, config)
	if clientDiags.HasError() {
		return clientDiags
	}

	lb, err := client.LoadBalancer().LoadBalancers().Get(ctx, d.Id())
	if err != nil {
		if isNotFoundError(err) {
			d.SetId("")
			return nil
		}
		return diag.Errorf("error reading load balancer: %s", err)
	}

	diags = setDiag(d, "name", lb.Metadata.Id, diags)
	diags = setDiag(d, "project", resolveProject(d, config), diags)
	diags = setDiag(d, "region", derefString(lb.Metadata.Region), diags)
	diags = setDiag(d, "lb_id", lb.Metadata.Uid.String(), diags)
	diags = setDiag(d, "created_at", lb.Metadata.CreationTimestamp.Format(time.RFC3339), diags)
	diags = setDiag(d, "public_ip_ref", lb.Spec.PublicIPRef, diags)
	diags = setDiag(d, "backend_network", flattenLoadBalancerBackendNetwork(lb.Spec.BackendNetwork), diags)
	diags = setDiag(d, "listener", flattenLoadBalancerListeners(lb.Spec.Listeners), diags)

	if lb.Metadata.UserLabels != nil && len(*lb.Metadata.UserLabels) > 0 {
		diags = setDiag(d, "user_labels", flattenLabels(lb.Metadata.UserLabels), diags)
	}

	diags = setDiag(d, "system_labels", flattenLabels(lb.Metadata.SystemLabels), diags)
	diags = setDiag(d, "fqid", client.LoadBalancer().LoadBalancerRef(lb.Metadata.Id), diags)

	if lb.Status.Networking != nil && lb.Status.Networking.PublicIPv4Address != nil {
		diags = setDiag(d, "public_ipv4_address", *lb.Status.Networking.PublicIPv4Address, diags)
	} else {
		diags = setDiag(d, "public_ipv4_address", "", diags)
	}

	return diags
}

func resourceLoadBalancerUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	lbClient := client.LoadBalancer()

	// GET-then-PATCH: a concurrent write (e.g. the controller updating status)
	// invalidates the fetched resourceVersion and the PATCH fails with 409.
	err := retryOnConflict(ctx, d.Timeout(schema.TimeoutUpdate), func() error {
		lb, err := lbClient.LoadBalancers().Get(ctx, d.Id())
		if err != nil {
			return fmt.Errorf("error reading load balancer %s: %w", d.Id(), err)
		}

		if d.HasChange("listener") {
			listeners := expandLoadBalancerListeners(d.Get("listener").(*schema.Set))
			lb.Spec.Listeners = &listeners
		}

		if d.HasChange("user_labels") {
			if labels, ok := d.GetOk("user_labels"); ok {
				userLabels := make(lbtypes.UserLabels)
				for k, v := range labels.(map[string]interface{}) {
					userLabels[k] = v.(string)
				}
				lb.Metadata.UserLabels = &userLabels
			} else {
				lb.Metadata.UserLabels = nil
			}
		}

		if _, err := lbClient.LoadBalancers().Patch(ctx, d.Id(), lb); err != nil {
			return fmt.Errorf("error updating load balancer %s: %w", d.Id(), err)
		}
		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	return resourceLoadBalancerRead(ctx, d, meta)
}

func resourceLoadBalancerDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	config := meta.(*ProviderConfig)

	client, diags := resolveClient(d, config)
	if diags.HasError() {
		return diags
	}

	err := client.LoadBalancer().LoadBalancers().Delete(ctx, d.Id())
	if err != nil {
		if !isNotFoundError(err) {
			return diag.Errorf("error deleting load balancer %s: %s", d.Id(), err)
		}
		d.SetId("")
		return nil
	}

	timeout := d.Timeout(schema.TimeoutDelete)
	if err := client.LoadBalancer().LoadBalancers().WaitForDeleted(ctx, d.Id(), timeout); err != nil {
		return diag.Errorf("error waiting for load balancer %s to be deleted: %s", d.Id(), err)
	}

	d.SetId("")
	return nil
}

func expandLoadBalancerBackendNetwork(blocks []interface{}) *lbtypes.LoadbalancerSpecBackendNetwork {
	if len(blocks) == 0 {
		return nil
	}
	m := blocks[0].(map[string]interface{})
	network := &lbtypes.LoadbalancerSpecBackendNetwork{VpcRef: m[loadBalancerVPCRefKey].(string)}
	for _, item := range m[loadBalancerSubnetKey].(*schema.Set).List() {
		subnet := item.(map[string]interface{})
		network.Subnets = append(network.Subnets, struct {
			SubnetRef string                                            `json:"subnetRef"`
			Zone      lbtypes.LoadbalancerSpecBackendNetworkSubnetsZone `json:"zone"`
		}{SubnetRef: subnet[loadBalancerSubnetRefKey].(string), Zone: lbtypes.LoadbalancerSpecBackendNetworkSubnetsZone(subnet[loadBalancerZoneKey].(string))})
	}
	return network
}

func flattenLoadBalancerBackendNetwork(network *lbtypes.LoadbalancerSpecBackendNetwork) []interface{} {
	if network == nil {
		return nil
	}
	subnets := make([]interface{}, 0, len(network.Subnets))
	for _, subnet := range network.Subnets {
		subnets = append(subnets, map[string]interface{}{loadBalancerZoneKey: string(subnet.Zone), loadBalancerSubnetRefKey: subnet.SubnetRef})
	}
	return []interface{}{map[string]interface{}{loadBalancerVPCRefKey: network.VpcRef, loadBalancerSubnetKey: subnets}}
}

func expandLoadBalancerListeners(listenersSet *schema.Set) []lbtypes.LoadbalancerSpecListenersItem {
	listeners := make([]lbtypes.LoadbalancerSpecListenersItem, 0, listenersSet.Len())

	for _, item := range listenersSet.List() {
		m := item.(map[string]interface{})

		l := lbtypes.LoadbalancerSpecListenersItem{
			Protocol: lbtypes.LoadbalancerSpecListenersItemProtocol(m["protocol"].(string)),
			Port:     int32(m["port"].(int)),
		}

		if name, ok := m["name"].(string); ok && name != "" {
			l.Name = &name
		}

		if routeRefs, ok := m["route_refs"]; ok {
			refs := make([]string, 0)
			for _, r := range routeRefs.(*schema.Set).List() {
				refs = append(refs, r.(string))
			}
			if len(refs) > 0 {
				l.RouteRefs = &refs
			}
		}
		if blocks := m["tls"].([]interface{}); len(blocks) > 0 {
			l.Tls = &struct {
				CertificateRef string `json:"certificateRef"`
			}{
				CertificateRef: blocks[0].(map[string]interface{})[loadBalancerCertificateRefKey].(string),
			}
		}

		listeners = append(listeners, l)
	}

	return listeners
}

func flattenLoadBalancerListeners(listeners *[]lbtypes.LoadbalancerSpecListenersItem) []interface{} {
	if listeners == nil {
		return nil
	}

	result := make([]interface{}, 0, len(*listeners))

	for _, l := range *listeners {
		m := map[string]interface{}{
			"protocol": string(l.Protocol),
			"port":     int(l.Port),
		}

		if l.Name != nil {
			m["name"] = *l.Name
		} else {
			m["name"] = ""
		}

		if l.RouteRefs != nil {
			m["route_refs"] = *l.RouteRefs
		} else {
			m["route_refs"] = []string{}
		}
		m["tls"] = []interface{}{}
		if l.Tls != nil {
			m["tls"] = []interface{}{map[string]interface{}{loadBalancerCertificateRefKey: l.Tls.CertificateRef}}
		}

		result = append(result, m)
	}

	return result
}

func validateLoadBalancerListeners(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !newValueWhollyKnown(d, "listener") {
		return nil
	}
	names := make(map[string]bool)
	ports := make(map[int]bool)
	for _, item := range d.Get("listener").(*schema.Set).List() {
		listener := item.(map[string]interface{})
		name := listener["name"].(string)
		if name != "" && names[name] {
			return fmt.Errorf("listener names must be unique: %q", name)
		}
		names[name] = true
		port := listener["port"].(int)
		if ports[port] {
			return fmt.Errorf("listener ports must be unique: %d", port)
		}
		ports[port] = true
		hasTLS := len(listener["tls"].([]interface{})) > 0
		protocol := listener["protocol"].(string)
		if protocol == string(lbtypes.HTTPS) && !hasTLS {
			return fmt.Errorf("listener TLS settings are required for HTTPS")
		}
		if protocol != string(lbtypes.HTTPS) && hasTLS {
			return fmt.Errorf("listener TLS settings are forbidden for %s", protocol)
		}
	}
	return nil
}
