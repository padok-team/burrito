package stategraph

import (
	"encoding/json"
	"os"
	"testing"
)

// real.tfstate is a genuine terraform.tfstate produced by `terraform apply` on a
// config exercising count, for_each, a child module, a transitive dependency and
// a sensitive attribute.
func loadRealGraph(t *testing.T) Graph {
	t.Helper()
	data, err := os.ReadFile("testdata/real.tfstate.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	out, err := BuildGraphFromState(data)
	if err != nil {
		t.Fatalf("BuildGraphFromState returned error: %v", err)
	}
	var g Graph
	if err := json.Unmarshal(out, &g); err != nil {
		t.Fatalf("output is not a valid Graph: %v", err)
	}
	return g
}

func nodeByAddr(g Graph, addr string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].Addr == addr {
			return &g.Nodes[i]
		}
	}
	return nil
}

func TestBuildGraphFromStateGroupsInstances(t *testing.T) {
	g := loadRealGraph(t)

	// count = 3 must collapse into a single node carrying 3 instances.
	workers := nodeByAddr(g, "null_resource.workers")
	if workers == nil {
		t.Fatalf("null_resource.workers node missing, got nodes: %+v", g.Nodes)
	}
	if workers.InstancesCount != 3 {
		t.Errorf("workers instances_count = %d, want 3", workers.InstancesCount)
	}

	// for_each with 2 keys must collapse into a single node with 2 instances.
	regions := nodeByAddr(g, "null_resource.regions")
	if regions == nil {
		t.Fatalf("null_resource.regions node missing")
	}
	if regions.InstancesCount != 2 {
		t.Errorf("regions instances_count = %d, want 2", regions.InstancesCount)
	}

	// A resource inside a child module must be present and tagged with its module.
	inner := nodeByAddr(g, "module.nested.null_resource.inner")
	if inner == nil {
		t.Fatalf("module.nested.null_resource.inner node missing")
	}
	if inner.Module == "" {
		t.Errorf("module resource has empty Module field")
	}
}

func TestBuildGraphFromStateEdgesResolveToNodes(t *testing.T) {
	g := loadRealGraph(t)

	if len(g.Edges) == 0 {
		t.Fatal("no edges built from a state that has dependencies")
	}

	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
	}
	for _, e := range g.Edges {
		if !ids[e.From] {
			t.Errorf("edge %s->%s: From is not an existing node id", e.From, e.To)
		}
		if !ids[e.To] {
			t.Errorf("edge %s->%s: To is not an existing node id", e.From, e.To)
		}
		if e.From == e.To {
			t.Errorf("self edge on %s", e.From)
		}
	}

	// Dependencies must be de-duplicated: count=3 all depending on random_pet.base
	// must not yield 3 identical edges.
	seen := map[string]int{}
	for _, e := range g.Edges {
		seen[e.From+"->"+e.To]++
	}
	for k, n := range seen {
		if n > 1 {
			t.Errorf("duplicate edge %s appears %d times", k, n)
		}
	}
}

func TestBuildGraphFromStateFiltersSensitiveAttributes(t *testing.T) {
	g := loadRealGraph(t)

	secret := nodeByAddr(g, "random_password.secret")
	if secret == nil {
		t.Fatal("random_password.secret node missing")
	}
	// The generated password is flagged sensitive in state; it must not leak
	// into the graph served to the dashboard.
	raw, err := json.Marshal(secret)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, inst := range secret.Instances {
		if v, ok := inst.Attributes["result"]; ok {
			t.Errorf("sensitive attribute 'result' exposed in graph: %v (node json: %s)", v, raw)
		}
	}
}

func TestBuildGraphFromStateRejectsInvalidJSON(t *testing.T) {
	if _, err := BuildGraphFromState([]byte("not json")); err == nil {
		t.Fatal("expected an error on malformed state, got nil")
	}
}

// Resources of a module called with count or for_each are stored under the
// module instance (module.svc[0]), while dependencies are recorded as
// configuration addresses (module.svc.null_resource.a), without instance keys.
func TestBuildGraphFromStateResolvesDependenciesInModuleInstances(t *testing.T) {
	state := `{
  "version": 4,
  "resources": [
    {"module": "module.svc[0]", "mode": "managed", "type": "null_resource", "name": "a",
     "instances": [{"attributes": {"id": "1"}}]},
    {"module": "module.svc[0]", "mode": "managed", "type": "null_resource", "name": "b",
     "instances": [{"attributes": {"id": "2"}, "dependencies": ["module.svc.null_resource.a"]}]},
    {"module": "module.svc[1]", "mode": "managed", "type": "null_resource", "name": "a",
     "instances": [{"attributes": {"id": "3"}}]},
    {"module": "module.svc[1]", "mode": "managed", "type": "null_resource", "name": "b",
     "instances": [{"attributes": {"id": "4"}, "dependencies": ["module.svc.null_resource.a"]}]},
    {"module": "module.env[\"eu.west\"]", "mode": "managed", "type": "null_resource", "name": "p",
     "instances": [{"attributes": {"id": "5"}}]},
    {"module": "module.env[\"us\"]", "mode": "managed", "type": "null_resource", "name": "p",
     "instances": [{"attributes": {"id": "6"}}]},
    {"module": "module.env[\"eu.west\"].module.inner[0]", "mode": "managed", "type": "null_resource", "name": "c",
     "instances": [{"attributes": {"id": "7"}, "dependencies": ["module.env.null_resource.p"]}]},
    {"mode": "managed", "type": "null_resource", "name": "root",
     "instances": [{"attributes": {"id": "8"}, "dependencies": ["module.svc.null_resource.b"]}]}
  ]
}`
	out, err := BuildGraphFromState([]byte(state))
	if err != nil {
		t.Fatalf("BuildGraphFromState returned error: %v", err)
	}
	var g Graph
	if err := json.Unmarshal(out, &g); err != nil {
		t.Fatalf("output is not a valid Graph: %v", err)
	}
	got := map[string]bool{}
	for _, e := range g.Edges {
		got[e.From+" -> "+e.To] = true
	}

	want := []string{
		// Within a module instance, a dependency points to the same instance.
		"module.svc[0].null_resource.a -> module.svc[0].null_resource.b",
		"module.svc[1].null_resource.a -> module.svc[1].null_resource.b",
		// From outside the module, a dependency points to every instance.
		"module.svc[0].null_resource.b -> null_resource.root",
		"module.svc[1].null_resource.b -> null_resource.root",
		// A child module depends on its own parent instance only.
		`module.env["eu.west"].null_resource.p -> module.env["eu.west"].module.inner[0].null_resource.c`,
	}
	for _, e := range want {
		if !got[e] {
			t.Errorf("missing edge %s, got edges: %v", e, g.Edges)
		}
	}
	if len(g.Edges) != len(want) {
		t.Errorf("got %d edges, want %d: %v", len(g.Edges), len(want), g.Edges)
	}
}

func TestModuleSteps(t *testing.T) {
	cases := []struct {
		module string
		steps  []string
		config string
	}{
		{module: "", steps: nil, config: "null_resource.x"},
		{module: "module.a", steps: []string{"module.a"}, config: "module.a.null_resource.x"},
		{module: "module.a[0]", steps: []string{"module.a[0]"}, config: "module.a.null_resource.x"},
		{
			module: `module.a["x.y"].module.b[12]`,
			steps:  []string{`module.a["x.y"]`, "module.b[12]"},
			config: "module.a.module.b.null_resource.x",
		},
		{
			module: `module.a["q\"].z"].module.b`,
			steps:  []string{`module.a["q\"].z"]`, "module.b"},
			config: "module.a.module.b.null_resource.x",
		},
	}
	for _, tc := range cases {
		steps := moduleSteps(tc.module)
		if len(steps) != len(tc.steps) {
			t.Errorf("moduleSteps(%q) = %q, want %q", tc.module, steps, tc.steps)
			continue
		}
		for i := range steps {
			if steps[i] != tc.steps[i] {
				t.Errorf("moduleSteps(%q) = %q, want %q", tc.module, steps, tc.steps)
				break
			}
		}
		r := Resource{Module: tc.module, Mode: "managed", Type: "null_resource", Name: "x"}
		if got := resourceConfigAddr(r); got != tc.config {
			t.Errorf("resourceConfigAddr(%q) = %q, want %q", tc.module, got, tc.config)
		}
	}
}
