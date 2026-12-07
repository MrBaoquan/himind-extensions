package main

import (
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

func TestFeedbackWorkItemLifecycleAndRetry(t *testing.T) {
	root := t.TempDir()
	single, multi1, multi2 := t.TempDir(), t.TempDir(), t.TempDir()
	org, account, group := "fixture-org", "fixture-user", "fixture-group"
	first := productfeedback.Message{Platform: "dingtalk", OrganizationID: org, AccountID: account,
		ConversationID: group, MessageID: "message-1", Title: "导出失败", Kind: "bug", Text: "导出失败"}
	second := first
	second.MessageID, second.ReplyState, second.ReplyExcerpt = "message-2", "quoted_reply", "已收到"
	third := second
	third.MessageID = "message-3"
	snapshot := agentWorkspaceSnapshot{
		Revision: "fixture-v1",
		Projects: []agentWorkspaceProject{{ID: "p1", Name: "项目甲", Status: "active"}, {ID: "p2", Name: "项目乙", Status: "active"}},
		Workspaces: []agentWorkspaceBinding{
			{ID: "single", ProjectID: "p1", Path: single},
			{ID: "multi1", ProjectID: "p2", Path: multi1}, {ID: "multi2", ProjectID: "p2", Path: multi2},
			{ID: "missing", ProjectID: "p1", Path: single + "/missing"},
		},
	}
	var attempts atomic.Int32
	materialBroker(t, func(capability string, input map[string]any) (any, int) {
		switch capability {
		case "workspace.registry.project.list":
			return snapshot, 200
		case "workspace.registry.context.get":
			return map[string]any{"matched": false}, 200
		case productfeedback.Capability:
			if input["conversation_id"] != group {
				t.Errorf("out-of-scope group: %v", input)
			}
			switch attempts.Add(1) {
			case 1:
				return nil, 503
			case 3:
				if input["organization_id"] != org || input["account_id"] != account {
					t.Errorf("source identity not pinned: %v", input)
				}
			}
			return productfeedback.Response{OrganizationID: org, AccountID: account, Messages: []productfeedback.Message{first, second, third}}, 200
		default:
			t.Errorf("unexpected broker call: %s", capability)
			return nil, 404
		}
	})
	must := func(value any, err error) any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if err := os.WriteFile(workItemsPath(root), []byte(`{"schema_version":"work-log-work-items.v1","items":[{"id":"wi-legacy","project_id":"p1","title":"旧事项"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	must(saveFeedbackSource(root, feedbackSource{ConversationID: group}))
	ordinary := feedbackInput{WorkItemID: "wi-legacy", Route: "mission", WorkspaceID: "single", Permission: "workspace_write"}
	plain := must(prepareFeedbackHandoff(root, ordinary)).(map[string]any)["handoff"].(feedbackHandoff)
	if len(plain.MessageRefs) != 0 || strings.Contains(plain.Draft, "钉钉") || !strings.Contains(plain.Draft, "旧事项") {
		t.Fatalf("ordinary work item picked up feedback-specific material: %+v", plain)
	}
	if _, err := collectFeedback(root, group, 7); err == nil {
		t.Fatal("collector failure was hidden")
	}
	file := must(readWorkItems(root)).(workItemsFile)
	if len(file.Feedback.Messages) != 0 || len(file.Items) != 1 || file.Items[0].Status != "todo" {
		t.Fatalf("failure wrote feedback or legacy item was lost: %+v", file)
	}
	if got := must(collectFeedback(root, group, 7)).(map[string]any)["added"]; got != 3 {
		t.Fatalf("added=%v", got)
	}
	confirm := feedbackInput{FeedbackIDs: []string{first.Key(), second.Key()}, Title: "已审阅标题", Kind: "bug", Notes: "手工整理", Missing: []string{"版本"}}
	if _, err := confirmFeedback(root, confirm); err == nil {
		t.Fatal("unbound source silently chose a project")
	}
	must(saveFeedbackSource(root, feedbackSource{ConversationID: group, ProjectID: "p1"}))
	item := must(confirmFeedback(root, confirm)).(workItem)
	must(workItemUpdateCap(input{LogRoot: root, WorkItemID: item.ID, Patch: map[string]any{
		"title": "人工修订", "notes": "修订内容", "scheduled_for": "2026-12-04", "status": "in_progress",
	}}))
	if got := must(collectFeedback(root, group, 7)).(map[string]any)["added"]; got != 0 {
		t.Fatalf("repeat collector added %v", got)
	}
	confirm.FeedbackIDs = []string{third.Key(), second.Key(), first.Key()}
	replay := must(confirmFeedback(root, confirm)).(workItem)
	if replay.ID != item.ID || replay.Title != "人工修订" || replay.Notes != "修订内容" ||
		replay.ScheduledFor != "2026-12-04" || replay.Status != "in_progress" || len(replay.FeedbackIDs) != 3 {
		t.Fatalf("repeat confirmation modified the work item: %+v", replay)
	}
	conversation := feedbackInput{WorkItemID: item.ID, Route: "conversation"}
	if got := must(prepareFeedbackHandoff(root, conversation)).(map[string]any)["suggested"]; got != "single" {
		t.Fatalf("unique valid workspace suggestion=%v", got)
	}
	conversation.ProjectID = "p2"
	choices := must(prepareFeedbackHandoff(root, conversation)).(map[string]any)
	if choices["suggested"] != "" || len(choices["workspaces"].([]agentWorkspaceBinding)) != 2 {
		t.Fatalf("multi-directory override: %+v", choices)
	}
	conversation.WorkspaceID = "single"
	if _, err := prepareFeedbackHandoff(root, conversation); err == nil {
		t.Fatal("accepted a workspace from another project")
	}
	conversation.WorkspaceID = "multi2"
	frozen := must(prepareFeedbackHandoff(root, conversation)).(map[string]any)["handoff"].(feedbackHandoff)
	if frozen.ProjectID != "p2" || frozen.WorkItemID != item.ID || len(frozen.MessageRefs) != 3 || !strings.Contains(frozen.Draft, "人工修订") {
		t.Fatalf("handoff lost work-item identity: %+v", frozen)
	}
	must(workItemUpdateCap(input{LogRoot: root, WorkItemID: item.ID, Patch: map[string]any{"notes": "交接后修订"}}))
	if got := must(prepareFeedbackHandoff(root, conversation)).(map[string]any)["handoff"]; !reflect.DeepEqual(frozen, got) {
		t.Fatalf("retry changed frozen payload: %+v", got)
	}
	mission := feedbackInput{WorkItemID: item.ID, Route: "mission", WorkspaceID: "single"}
	if _, err := prepareFeedbackHandoff(root, mission); err == nil {
		t.Fatal("mission intent silently chose permission")
	}
	mission.Permission = "workspace_write"
	if got := must(prepareFeedbackHandoff(root, mission)).(map[string]any)["handoff"].(feedbackHandoff); got.WorkItemID != frozen.WorkItemID {
		t.Fatalf("handoff routes lost shared identity: %+v", got)
	}
	log := feedbackInput{WorkItemID: item.ID, Date: "2026-12-04", Stage: "跟进", Evidence: "已核对当前处理状态"}
	must(feedbackLog(root, log))
	must(feedbackLog(root, log))
	day := must(readDay(root, log.Date)).(dayFile)
	if len(day.Entries) != 1 || !reflect.DeepEqual(day.Entries[0].Refs, []ref{{Type: "work_item", Value: item.ID}}) {
		t.Fatalf("work log backlink or retry failed: %+v", day.Entries)
	}
}

func TestCompleteWorkItemRecordsResultAndKeepsExactBacklinks(t *testing.T) {
	root := t.TempDir()
	materialBroker(t, func(name string, _ map[string]any) (any, int) {
		if name == "workspace.registry.project.list" {
			return agentWorkspaceSnapshot{Revision: "fixture-v1", Projects: []agentWorkspaceProject{}, Workspaces: []agentWorkspaceBinding{}}, 200
		}
		t.Errorf("unexpected capability: %s", name)
		return nil, 404
	})
	items := []workItem{
		{ID: "fixture", Title: "现场调试", Status: "waiting", WaitingOn: "同事", WaitingFor: "资料", FollowUpDate: "2026-12-07", ScheduledFor: "2026-12-07", RemainingMinutes: 30},
		{ID: "fixture-other", Title: "另一项工作", Status: "cancelled"},
	}
	if err := writeWorkItems(root, workItemsFile{Items: items}); err != nil {
		t.Fatal(err)
	}
	log := feedbackInput{Date: "2026-12-07", WorkItemID: items[0].ID, Stage: "跟进", Evidence: "等待现场确认"}
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatal(err)
	}
	file, err := readWorkItems(root)
	if err != nil || file.Items[0].Status != "waiting" {
		t.Fatalf("progress changed work item status: %+v, %v", file, err)
	}
	log.Complete, log.Stage, log.Evidence = true, "验证", "已核对实际结果"
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatal(err)
	}
	file, err = readWorkItems(root)
	if err != nil {
		t.Fatal(err)
	}
	done := file.Items[0]
	if done.Status != "done" || done.CompletedAt == "" || done.WaitingOn != "" || done.WaitingFor != "" ||
		done.FollowUpDate != "" || done.RemainingMinutes != 0 || done.ScheduledFor != items[0].ScheduledFor {
		t.Fatalf("completed work item: %+v", done)
	}
	if len(done.StatusHistory) != 2 || done.StatusHistory[0].Reason != "资料" ||
		done.StatusHistory[1].Status != "done" || done.StatusHistory[1].EntryID == "" {
		t.Fatalf("completion history lost the blocker or log link: %+v", done.StatusHistory)
	}
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatal(err)
	}
	retried, err := readWorkItems(root)
	if err != nil || !reflect.DeepEqual(done, retried.Items[0]) {
		t.Fatalf("retry changed completed item: %+v, %v", retried, err)
	}
	log.WorkItemID = items[1].ID
	if _, err := feedbackLog(root, log); err == nil {
		t.Fatal("completion succeeded on a cancelled item")
	}
	log.Complete = false
	if _, err := feedbackLog(root, log); err != nil {
		t.Fatal(err)
	}
	result, err := listEntries(input{LogRoot: root, WorkItemID: items[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	entries := result.(map[string]any)["entries"].([]entry)
	if len(entries) != 2 || entries[0].EntryID == entries[1].EntryID {
		t.Fatalf("expected two distinct linked entries: %+v", entries)
	}
	for _, record := range entries {
		if !reflect.DeepEqual(record.Refs, []ref{{Type: "work_item", Value: items[0].ID}}) {
			t.Fatalf("unexpected linked entry: %+v", record)
		}
	}
}
