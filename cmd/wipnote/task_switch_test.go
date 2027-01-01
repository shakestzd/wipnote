package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/db"
)

func TestOwnershipInheritedTasksStayInFamily(t *testing.T) {
	p, id := taskSessionFixture(t)
	must(t, agent.RegisterSessionFamilyForSwitch(projectDirFlag, taskTestSession, "shared", "switch"))
	tasks := []string{createTestTask(t, "one"), createTestTask(t, "two")}
	_, _, err := claimLedgerStore(p.ProjectDir).Open(taskTestSession, claimledger.Episode{
		SessionID: taskTestSession, AgentID: db.AgentRootSentinel, WorkItemID: id, SwitchID: "switch"})
	must(t, err)
	for _, task := range tasks {
		out := taskTestOK(t, fmt.Sprintf(`{"taskId":%q,"subject":"edited"}`, task), "update")
		if !strings.Contains(out, `"success":true`) {
			t.Fatal(out)
		}
	}
	list, err := p.Tasks("shared", "").List()
	if err != nil || len(list) != 2 || list[0].Subject != "edited" || list[1].Subject != "edited" {
		t.Fatalf("family after edits %v %v", list, err)
	}
	must(t, moveSessionTasks(p, taskTestSession, "", id))
	named, err := p.Features.Get(id)
	if err != nil || len(named.Steps) != 2 {
		t.Fatalf("explicit claim %v %v", named, err)
	}
}
