// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 evroc

package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	evroc "github.com/evroc-oss/evroc-go-sdk"
	"github.com/evroc-oss/evroc-go-sdk/loadbalancer"
	lbtypes "github.com/evroc-oss/evroc-go-sdk/types/loadbalancer"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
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

func loadBalancerNetworkSchema(description, vpcDescription, subnetDescription string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		MaxItems:    1,
		ForceNew:    true,
		Description: description,
		Elem: &schema.Resource{Schema: map[string]*schema.Schema{
			loadBalancerVPCRefKey: {
				Type:             schema.TypeString,
				Required:         true,
				ForceNew:         true,
				DiffSuppressFunc: suppressFQIDDiff,
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringIsNotWhiteSpace),
				Description:      vpcDescription,
			},
			loadBalancerSubnetKey: {
				Type:        schema.TypeSet,
				Required:    true,
				MinItems:    1,
				ForceNew:    true,
				Description: subnetDescription,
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
	}
}

func loadBalancerZonalAddressesSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Computed:    true,
		Description: "Private addresses of an internal load balancer, one entry per zone, ordered by zone.",
		Elem: &schema.Resource{Schema: map[string]*schema.Schema{
			loadBalancerZoneKey:    {Type: schema.TypeString, Computed: true, Description: "Zone the addresses belong to."},
			"private_ipv4_address": {Type: schema.TypeString, Computed: true, Description: "Private IPv4 address in this zone."},
			"ipv6_address":         {Type: schema.TypeString, Computed: true, Description: "IPv6 address in this zone."},
		}},
	}
}

func resourceLoadBalancer() *schema.Resource {
	return &schema.Resource{
		Description:   "Provides an evroc load balancer with TCP, HTTP, HTTPS, and TLS listeners for distributing traffic across backend services.",
		CustomizeDiff: customdiff.All(validateLoadBalancerScheme, validateLoadBalancerListeners),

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
				Optional:         true,
				ForceNew:         true,
				DiffSuppressFunc: suppressFQIDDiff,
				Description:      "Fully qualified reference to the public IP for the load balancer (e.g., evroc_public_ip.my_ip.fqid). Required when scheme is External, not allowed when it is Internal.",
			},
			"scheme": {
				Type:             schema.TypeString,
				Optional:         true,
				ForceNew:         true,
				Default:          string(lbtypes.External),
				DiffSuppressFunc: suppressUnsetSchemeDiff,
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{string(lbtypes.External), string(lbtypes.Internal)}, false)),
				Description:      "How clients reach the load balancer. External uses a public IP. Internal uses private addresses in your VPC. Defaults to External.",
			},
			"frontend_network": loadBalancerNetworkSchema(
				"VPC and subnets that an internal load balancer takes its addresses from. Required when scheme is Internal, not allowed otherwise. Must use the same VPC and zones as backend_network.",
				"Fully qualified reference to the VPC that clients connect from.",
				"Subnets to allocate addresses from, with one subnet per zone."),
			"backend_network": loadBalancerNetworkSchema(
				"VPC and subnets for reaching backend VMs. Required when scheme is Internal. If omitted for an external load balancer, it attaches to the default VPC in every zone. When specified, the load balancer deploys only to the zones with a configured subnet.",
				"Fully qualified reference to the VPC containing the backend VMs.",
				"Subnets to attach to in the selected VPC, with one subnet per deployment zone."),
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
				Description: "Assigned public IPv4 address of the load balancer. Empty for an internal load balancer.",
			},
			"zonal_addresses": loadBalancerZonalAddressesSchema(),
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

	// External is the API default, so leave the field out for external load balancers.
	if scheme := lbtypes.LoadbalancerSpecScheme(d.Get("scheme").(string)); scheme == lbtypes.Internal {
		builder = builder.WithScheme(scheme)
	}

	request := builder.Build()
	request.Spec.FrontendNetwork = (*lbtypes.LoadbalancerSpecFrontendNetwork)(expandLoadBalancerNetwork(d.Get("frontend_network").([]interface{})))
	request.Spec.BackendNetwork = expandLoadBalancerNetwork(d.Get("backend_network").([]interface{}))
	lb, err := client.LoadBalancer().LoadBalancers().Create(ctx, request)
	if err != nil {
		return diag.Errorf("error creating load balancer %s: %s", name, err)
	}

	d.SetId(lb.Metadata.Id)
	d.Set("project", resolveProject(d, config))

	timeout := d.Timeout(schema.TimeoutCreate)
	readyLB, err := client.LoadBalancer().LoadBalancers().WaitForReady(ctx, name, timeout)
	if err != nil {
		return diag.Errorf("error waiting for load balancer %s to be ready: %s%s", name, err, loadBalancerNotReadyReason(ctx, client, name))
	}

	d.SetId(readyLB.Metadata.Id)

	return resourceLoadBalancerRead(ctx, d, meta)
}

// loadBalancerNotReadyReason returns the API's explanation for a load balancer that isn't ready, or "".
func loadBalancerNotReadyReason(ctx context.Context, client *evroc.Client, name string) string {
	// The create timeout has usually expired the original context by now.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	lb, err := client.LoadBalancer().LoadBalancers().Get(ctx, name)
	if err != nil || lb.Status.Conditions == nil {
		return ""
	}
	for _, condition := range *lb.Status.Conditions {
		if condition.Type == readyCondition && condition.Message != "" {
			return ": " + condition.Message
		}
	}
	return ""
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
	diags = setDiag(d, "public_ip_ref", derefString(lb.Spec.PublicIPRef), diags)
	diags = setDiag(d, "scheme", flattenLoadBalancerScheme(lb.Spec.Scheme), diags)
	diags = setDiag(d, "frontend_network", flattenLoadBalancerNetwork((*lbtypes.LoadbalancerSpecBackendNetwork)(lb.Spec.FrontendNetwork)), diags)
	diags = setDiag(d, "backend_network", flattenLoadBalancerNetwork(lb.Spec.BackendNetwork), diags)
	diags = setDiag(d, "zonal_addresses", flattenLoadBalancerZonalAddresses(lb.Status.Networking), diags)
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

func expandLoadBalancerNetwork(blocks []interface{}) *lbtypes.LoadbalancerSpecBackendNetwork {
	if len(blocks) == 0 {
		return nil
	}
	m := blocks[0].(map[string]interface{})
	network := &lbtypes.LoadbalancerSpecBackendNetwork{VpcRef: m[loadBalancerVPCRefKey].(string)}
	for _, item := range m[loadBalancerSubnetKey].(*schema.Set).List() {
		subnet := item.(map[string]interface{})
		network.Subnets = append(network.Subnets, struct {
			SubnetRef string `json:"subnetRef"`
			Zone      string `json:"zone"`
		}{SubnetRef: subnet[loadBalancerSubnetRefKey].(string), Zone: subnet[loadBalancerZoneKey].(string)})
	}
	return network
}

// suppressUnsetSchemeDiff stops state written before scheme existed from forcing a replacement.
func suppressUnsetSchemeDiff(_, oldValue, newValue string, d *schema.ResourceData) bool {
	return d.Id() != "" && oldValue == "" && newValue == string(lbtypes.External)
}

func flattenLoadBalancerScheme(scheme *lbtypes.LoadbalancerSpecScheme) string {
	if scheme == nil || *scheme == "" {
		return string(lbtypes.External)
	}
	return string(*scheme)
}

func flattenLoadBalancerZonalAddresses(networking *lbtypes.LoadbalancerStatusNetworking) []interface{} {
	if networking == nil || networking.ZonalAddresses == nil {
		return nil
	}
	addresses := make([]interface{}, 0, len(*networking.ZonalAddresses))
	for _, address := range *networking.ZonalAddresses {
		addresses = append(addresses, map[string]interface{}{
			loadBalancerZoneKey:    address.Zone,
			"private_ipv4_address": derefString(address.PrivateIPv4Address),
			"ipv6_address":         derefString(address.Ipv6Address),
		})
	}
	sort.Slice(addresses, func(i, j int) bool {
		return addresses[i].(map[string]interface{})[loadBalancerZoneKey].(string) < addresses[j].(map[string]interface{})[loadBalancerZoneKey].(string)
	})
	return addresses
}

func flattenLoadBalancerNetwork(network *lbtypes.LoadbalancerSpecBackendNetwork) []interface{} {
	if network == nil {
		return nil
	}
	subnets := make([]interface{}, 0, len(network.Subnets))
	for _, subnet := range network.Subnets {
		subnets = append(subnets, map[string]interface{}{loadBalancerZoneKey: subnet.Zone, loadBalancerSubnetRefKey: subnet.SubnetRef})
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

// validateLoadBalancerScheme checks which network settings each scheme needs.
// Values that are not known yet are checked when Terraform plans again at apply.
func validateLoadBalancerScheme(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !d.NewValueKnown("scheme") {
		return nil
	}
	internal := d.Get("scheme").(string) == string(lbtypes.Internal)

	if d.NewValueKnown("public_ip_ref") {
		hasPublicIP := d.Get("public_ip_ref").(string) != ""
		if internal && hasPublicIP {
			return errors.New("public_ip_ref is not allowed when scheme is Internal")
		}
		if !internal && !hasPublicIP {
			return errors.New("public_ip_ref is required when scheme is External")
		}
	}

	// A block is present even when the references inside it are not known yet.
	if d.NewValueKnown("frontend_network") {
		hasFrontend := len(d.Get("frontend_network").([]interface{})) > 0
		if internal && !hasFrontend {
			return errors.New("frontend_network is required when scheme is Internal")
		}
		if !internal && hasFrontend {
			return errors.New("frontend_network is only allowed when scheme is Internal")
		}
	}
	if internal && d.NewValueKnown("backend_network") && len(d.Get("backend_network").([]interface{})) == 0 {
		return errors.New("backend_network is required when scheme is Internal")
	}
	if internal {
		return validateLoadBalancerZones(d.GetRawConfig())
	}
	return nil
}

func validateLoadBalancerZones(config cty.Value) error {
	if config.IsNull() {
		return nil
	}
	frontend, frontendKnown := loadBalancerConfigZones(config.GetAttr("frontend_network"))
	backend, backendKnown := loadBalancerConfigZones(config.GetAttr("backend_network"))
	if frontendKnown && backendKnown && !slices.Equal(frontend, backend) {
		return fmt.Errorf("frontend_network and backend_network must cover the same zones: frontend has %s, backend has %s",
			strings.Join(frontend, ", "), strings.Join(backend, ", "))
	}
	return nil
}

// loadBalancerConfigZones reads the zones from the raw configuration, where they are
// available even if the subnet references are not known yet.
func loadBalancerConfigZones(network cty.Value) ([]string, bool) {
	if !network.IsKnown() || network.IsNull() || network.LengthInt() != 1 {
		return nil, false
	}
	block := network.Index(cty.NumberIntVal(0))
	if !block.IsKnown() || block.IsNull() {
		return nil, false
	}
	subnets := block.GetAttr(loadBalancerSubnetKey)
	if !subnets.IsKnown() || subnets.IsNull() {
		return nil, false
	}
	var zones []string
	for it := subnets.ElementIterator(); it.Next(); {
		_, subnet := it.Element()
		if !subnet.IsKnown() || subnet.IsNull() {
			return nil, false
		}
		zone := subnet.GetAttr(loadBalancerZoneKey)
		if !zone.IsKnown() || zone.IsNull() {
			return nil, false
		}
		zones = append(zones, zone.AsString())
	}
	slices.Sort(zones)
	return slices.Compact(zones), true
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
