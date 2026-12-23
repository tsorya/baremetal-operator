/*
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package ironic

import (
	"net/http"
	"testing"

	"github.com/gophercloud/gophercloud/v2/openstack/baremetal/v1/nodes"
	metal3api "github.com/metal3-io/baremetal-operator/apis/metal3.io/v1alpha1"
	"github.com/metal3-io/baremetal-operator/pkg/hardwareutils/bmc"
	"github.com/metal3-io/baremetal-operator/pkg/provisioner"
	"github.com/metal3-io/baremetal-operator/pkg/provisioner/ironic/clients"
	_ "github.com/metal3-io/baremetal-operator/pkg/provisioner/ironic/testbmc"
	"github.com/metal3-io/baremetal-operator/pkg/provisioner/ironic/testserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSubHostTestProvisioner(t *testing.T, ironic *testserver.IronicMock) *ironicProvisioner {
	t.Helper()
	host := makeHost()
	auth := clients.AuthConfig{Type: clients.NoAuth}
	prov, err := newProvisionerWithSettings(host, bmc.Credentials{}, nullEventPublisher, ironic.Endpoint(), auth)
	require.NoError(t, err)
	return prov
}

func TestEnsureSubHostCreatesNode(t *testing.T) {
	var created nodes.Node
	ironic := testserver.NewIronic(t).
		CreateNodes(func(node nodes.Node) { created = node }).
		NoNode("myns~myhost~dpu0").
		NodeUpdate(nodes.Node{UUID: "node-0"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	uuid, result, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
	})
	require.NoError(t, err)
	assert.Empty(t, result.ErrorMessage)
	assert.Equal(t, "node-0", uuid)
	assert.Equal(t, false, created.DriverInfo["has_dedicated_power_supply"])
	assert.Equal(t, "agent", created.InspectInterface)

	updates := ironic.GetLastNodeUpdateRequestFor("node-0")
	require.NotEmpty(t, updates)
	assert.Contains(t, updates, nodes.UpdateOperation{
		Op:    nodes.AddOp,
		Path:  "/parent_node",
		Value: "parent-uuid",
	})
}

func TestEnsureSubHostSoftPowerOff(t *testing.T) {
	var created nodes.Node
	ironic := testserver.NewIronic(t).
		CreateNodes(func(node nodes.Node) { created = node }).
		NoNode("myns~myhost~dpu0").
		NodeUpdate(nodes.Node{UUID: "node-0"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:                   "dpu0",
		BMCAddress:             "redfish://10.0.0.1",
		BMCCredentials:         bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:             "parent-uuid",
		PowerOffPolicy:         metal3api.SubHostPowerOffBeforeParent,
		PowerOffAction:         metal3api.SubHostPowerOffActionSoft,
		PowerOffStateDetection: metal3api.SubHostPowerOffStateDetectionStandbyOffline,
	})
	require.NoError(t, err)
	assert.Equal(t, false, created.DriverInfo["has_dedicated_power_supply"])
	assert.Equal(t, "soft power off", created.DriverInfo["child_power_off_action"])
	assert.Equal(t, true, created.DriverInfo["child_power_off_with_parent"])
	assert.Equal(t, true, created.DriverInfo["redfish_require_standby_offline"])
}

func TestEnsureSubHostPowerOffNone(t *testing.T) {
	var created nodes.Node
	ironic := testserver.NewIronic(t).
		CreateNodes(func(node nodes.Node) { created = node }).
		NoNode("myns~myhost~dpu0").
		NodeUpdate(nodes.Node{UUID: "node-0"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffNone,
	})
	require.NoError(t, err)
	assert.Equal(t, true, created.DriverInfo["has_dedicated_power_supply"])
}

func TestEnsureSubHostUsesBMCInspectInterface(t *testing.T) {
	var created nodes.Node
	ironic := testserver.NewIronic(t).
		CreateNodes(func(node nodes.Node) { created = node }).
		NoNode("myns~myhost~dpu0").
		NodeUpdate(nodes.Node{UUID: "node-0"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "redfish://10.0.0.1",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
	})
	require.NoError(t, err)
	assert.Equal(t, "redfish", created.InspectInterface)
}

func TestEnsureSubHostUpdatesExistingNode(t *testing.T) {
	ironic := testserver.NewIronic(t).
		Node(nodes.Node{
			UUID:       "existing",
			DriverInfo: map[string]any{"has_dedicated_power_supply": false},
		}).
		NodeUpdate(nodes.Node{UUID: "existing"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	uuid, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffNone,
		ProvisionerID:  "existing",
	})
	require.NoError(t, err)
	assert.Equal(t, "existing", uuid)

	updates := ironic.GetLastNodeUpdateRequestFor("existing")
	require.NotEmpty(t, updates)
	var driverInfo map[string]any
	for _, update := range updates {
		if update.Path == "/driver_info" {
			driverInfo, _ = update.Value.(map[string]any)
		}
	}
	require.NotNil(t, driverInfo)
	assert.Equal(t, true, driverInfo["has_dedicated_power_supply"])
}

func TestEnsureSubHostClearsSoftPowerOffSettings(t *testing.T) {
	ironic := testserver.NewIronic(t).
		Node(nodes.Node{
			UUID: "existing",
			DriverInfo: map[string]any{
				"has_dedicated_power_supply":      false,
				"child_power_off_action":          "soft power off",
				"child_power_off_with_parent":     true,
				"redfish_require_standby_offline": true,
			},
		}).
		NodeUpdate(nodes.Node{UUID: "existing"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
		ProvisionerID:  "existing",
	})
	require.NoError(t, err)

	updates := ironic.GetLastNodeUpdateRequestFor("existing")
	require.NotEmpty(t, updates)
	var driverInfo map[string]any
	for _, update := range updates {
		if update.Path == "/driver_info" {
			driverInfo, _ = update.Value.(map[string]any)
		}
	}
	require.NotNil(t, driverInfo)
	assert.Equal(t, "power off", driverInfo["child_power_off_action"])
	assert.Equal(t, false, driverInfo["child_power_off_with_parent"])
	assert.Equal(t, false, driverInfo["redfish_require_standby_offline"])
}

func TestEnsureSubHostFindsExistingNodeByName(t *testing.T) {
	ironic := testserver.NewIronic(t).
		Node(nodes.Node{
			UUID:       "existing",
			Name:       "myns~myhost~dpu0",
			ParentNode: "parent-uuid",
			DriverInfo: map[string]any{"has_dedicated_power_supply": false},
		}).
		NodeUpdate(nodes.Node{UUID: "existing"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	uuid, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
	})
	require.NoError(t, err)
	assert.Equal(t, "existing", uuid)
}

func TestEnsureSubHostReturnsUUIDOnPatchFailure(t *testing.T) {
	ironic := testserver.NewIronic(t).
		CreateNodes(func(node nodes.Node) {}).
		NoNode("myns~myhost~dpu0").
		NodeUpdateError("node-0", http.StatusInternalServerError)
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	uuid, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
	})
	require.Error(t, err)
	assert.Equal(t, "node-0", uuid)
}

func TestEnsureSubHostSkipsUnchangedUpdate(t *testing.T) {
	access, err := bmc.NewAccessDetails("test://test.bmc/", false)
	require.NoError(t, err)
	driverInfo := access.DriverInfo(bmc.Credentials{Username: "user", Password: "pass"})
	driverInfo["has_dedicated_power_supply"] = false
	driverInfo["child_power_off_action"] = "power off"
	driverInfo["child_power_off_with_parent"] = false
	driverInfo["redfish_require_standby_offline"] = false
	delete(driverInfo, "test_password") // Ironic does not return passwords

	ironic := testserver.NewIronic(t).
		Node(nodes.Node{
			UUID:       "existing",
			DriverInfo: driverInfo,
			ParentNode: "parent-uuid",
		}).
		NodeUpdate(nodes.Node{UUID: "existing"})
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	uuid, _, err := prov.EnsureSubHost(t.Context(), provisioner.SubHostData{
		Name:           "dpu0",
		BMCAddress:     "test://test.bmc/",
		BMCCredentials: bmc.Credentials{Username: "user", Password: "pass"},
		ParentUUID:     "parent-uuid",
		PowerOffPolicy: metal3api.SubHostPowerOffBeforeParent,
		ProvisionerID:  "existing",
	})
	require.NoError(t, err)
	assert.Equal(t, "existing", uuid)
	assert.Empty(t, ironic.GetLastNodeUpdateRequestFor("existing"))
}

func TestDeleteSubHost(t *testing.T) {
	ironic := testserver.NewIronic(t).Delete("child-uuid")
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	result, err := prov.DeleteSubHost(t.Context(), provisioner.SubHostData{ProvisionerID: "child-uuid"})
	require.NoError(t, err)
	assert.Empty(t, result.ErrorMessage)
	assert.Contains(t, ironic.Requests, "/v1/nodes/child-uuid")
}

func TestDeleteSubHostByName(t *testing.T) {
	ironic := testserver.NewIronic(t).Delete("myns~myhost~dpu0")
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, err := prov.DeleteSubHost(t.Context(), provisioner.SubHostData{Name: "dpu0"})
	require.NoError(t, err)
	assert.Contains(t, ironic.Requests, "/v1/nodes/myns~myhost~dpu0")
}

func TestDeleteSubHostNotFound(t *testing.T) {
	ironic := testserver.NewIronic(t).DeleteError("missing", http.StatusNotFound)
	ironic.Start()
	defer ironic.Stop()

	prov := newSubHostTestProvisioner(t, ironic)
	_, err := prov.DeleteSubHost(t.Context(), provisioner.SubHostData{ProvisionerID: "missing"})
	require.NoError(t, err)
}
