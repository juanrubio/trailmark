package tui

import "testing"

func TestProjectKeyKeepsScopeWhileMemoriesLoad(t *testing.T) {
	m := testModel(t)
	m.mem = &memoriesState{open: true, loading: true, project: "/home/dev/repos/infra"}
	send(m, "p")
	if m.mem.project != "/home/dev/repos/infra" {
		t.Errorf("project became %q", m.mem.project)
	}
}
