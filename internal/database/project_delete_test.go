package database

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"cyberstrike-ai/internal/agentruntime"
	"go.uber.org/zap"
)

func TestProjectDeletionOwnership(t *testing.T) {
	db := newRBACTestDB(t)
	root := t.TempDir()
	db.SetChatUploadsDir(filepath.Join(root, "uploads"))
	db.SetAgentConversationDirs("", "", filepath.Join(root, "reduction"), filepath.Join(root, "workspace"))
	if err := db.SetAgentSessionDir(filepath.Join(root, "pi")); err != nil {
		t.Fatal(err)
	}

	schemaExec(t, db, `
		INSERT INTO projects(id,name,created_at,updated_at) VALUES
		 ('a','same name',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),('b','same name',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
		INSERT INTO conversations(id,title,project_id,created_at,updated_at) VALUES
		 ('chat-a','same title','a',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('chat-b','same title','b',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('chat-legacy','old run',NULL,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('chat-retest','retest inherited',NULL,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
		INSERT INTO messages(id,conversation_id,role,content,created_at,updated_at)
		 SELECT id,id,'user','message',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM conversations;
		INSERT INTO project_facts(id,project_id,fact_key,created_at,updated_at) VALUES
		 ('f-a','a','note',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),('f-b','b','note',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
		INSERT INTO deep_assessments(id,owner_user_id,project_id,name,status,payload,updated_at) VALUES
		 ('run-a','user','a','run','paused','{"archived":true}',CURRENT_TIMESTAMP),('run-b','user','b','run','paused','{}',CURRENT_TIMESTAMP);
		INSERT INTO deep_assessment_sessions VALUES ('run-a','step','chat-legacy'),('run-a','step','chat-b'),('run-b','step','chat-b');
		INSERT INTO vulnerabilities(id,conversation_id,project_id,title,severity,created_at,updated_at) VALUES
		 ('direct',NULL,'a','old','high',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('inherited','chat-a',NULL,'old','high',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('legacy',NULL,NULL,'old','high',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
		 ('moved','chat-a','b','keep','high',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
		INSERT INTO vulnerability_retests(conversation_id,source_conversation_id,vulnerability_id,source_project_id,snapshot_json)
		 VALUES('chat-retest','chat-a','inherited','','{}');
		INSERT INTO vulnerability_assessment_sources VALUES('legacy','run-a','run','step','step','chat-legacy');
		INSERT INTO assets(id,dedup_key,project_id,first_seen_at,last_seen_at,created_at,updated_at)
		 SELECT id,id,id,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM projects;
		INSERT INTO chat_upload_artifacts VALUES('shared/one.txt','chat-a','user',CURRENT_TIMESTAMP),('shared/two.txt','chat-b','user',CURRENT_TIMESTAMP),
         ('2026-12-01/chat-a/shared/keep','chat-b','user',CURRENT_TIMESTAMP);
		INSERT INTO c2_listeners(id,project_id,name,type,bind_port) SELECT id,id,'fixture','fixture',0 FROM projects;
		INSERT INTO c2_sessions(id,listener_id,implant_uuid) SELECT id,id,id FROM projects;
		INSERT INTO c2_payload_artifacts(filename,payload_id,listener_id,owner_user_id,created_at)
		 SELECT id||'.dat',id,id,'user',CURRENT_TIMESTAMP FROM projects;
		INSERT INTO c2_files(id,session_id,direction,remote_path,local_path) SELECT id,id,'upload','fixture','fixture' FROM projects;
		INSERT INTO c2_tasks(id,session_id,task_type,result_blob_path,conversation_id)
		 VALUES('a','a','fixture','results/a.txt','chat-a'),('b','b','fixture','results/b.txt','chat-a');
		INSERT INTO c2_events(id,level,category,session_id,task_id,message,data_json) VALUES
		 ('ev-sess-a','info','session','a','','up','{}'),
		 ('ev-listener-a','info','listener','','','started','{"listener_id":"a"}'),
		 ('ev-sess-b','info','session','b','','up','{}');
		INSERT INTO workflow_runs(id,workflow_id,workflow_version,conversation_id,project_id,status,started_at) VALUES
		 ('wf-a','wf',1,'chat-a','a','completed',CURRENT_TIMESTAMP),
		 ('wf-b','wf',1,'chat-b','b','completed',CURRENT_TIMESTAMP);
		INSERT INTO tool_executions(id,tool_name,arguments,status,start_time,conversation_id)
		 SELECT id,'fixture','{}','completed',CURRENT_TIMESTAMP,id FROM conversations;
	`)
	knowledgePath := filepath.Join(root, "knowledge.db")
	knowledge, err := NewKnowledgeDB(knowledgePath, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer knowledge.Close()
	ckptDir := filepath.Join(root, "workflow-checkpoints")
	db.SetProjectCleanupStores(knowledgePath, filepath.Join(root, "c2"), ckptDir)
	schemaExec(t, knowledge, `INSERT INTO knowledge_retrieval_logs(id,conversation_id,query,created_at)
		VALUES('aa','chat-a','private',CURRENT_TIMESTAMP),('bb','chat-b','other',CURRENT_TIMESTAMP)`)

	gone := []string{
		"workspace/projects/a/file", "workspace/conversations/chat-a/old", "uploads/2026-12-01/chat-a/shared/old",
		"c2/uploads/a.bin", "c2/downstream/a.bin", "c2/payloads/a.dat", "c2/results/a.txt",
		"reduction/projects/a/file", "uploads/2026-12-01/chat-legacy/old", "uploads/2026-12-01/chat-retest/old", "uploads/shared/one.txt",
		"workflow-checkpoints/wf-a.ckpt", "workflow-checkpoints/wf-a.ckpt.tmp",
		filepath.Join("pi", agentruntime.ConversationStorageKey("chat-a"), "session.jsonl"),
		filepath.Join("pi", agentruntime.ConversationStorageKey("chat-retest"), "session.jsonl"),
	}
	kept := []string{
		"workspace/projects/b/file", "c2/payloads/b.dat", "uploads/2026-12-01/chat-a/shared/keep",
		"uploads/shared/two.txt", "uploads/2026-12-01/chat-b/file", "workflow-checkpoints/wf-b.ckpt",
	}
	for _, file := range append(append([]string{}, gone...), kept...) {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.DeleteProject("a"); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]string{
		"projects": "b", "conversations": "chat-b", "messages": "chat-b", "project_facts": "f-b",
		"deep_assessments": "run-b", "vulnerabilities": "moved", "assets": "b", "tool_executions": "chat-b",
		"c2_events": "ev-sess-b", "workflow_runs": "wf-b",
	} {
		var got string
		if err := db.QueryRow("SELECT COALESCE(group_concat(id), '') FROM " + table).Scan(&got); err != nil || got != want {
			t.Errorf("%s IDs = %q, want %q (err %v)", table, got, want, err)
		}
	}
	var bTaskConv string
	if err := db.QueryRow("SELECT COALESCE(conversation_id, '') FROM c2_tasks WHERE id='b'").Scan(&bTaskConv); err != nil || bTaskConv != "" {
		t.Fatalf("c2_tasks.conversation_id = %q, err = %v, want cleared", bTaskConv, err)
	}
	var keptLog string
	if err := knowledge.QueryRow("SELECT group_concat(id) FROM knowledge_retrieval_logs").Scan(&keptLog); err != nil || keptLog != "bb" {
		t.Fatalf("knowledge logs %q, %v", keptLog, err)
	}
	for _, file := range gone {
		if _, err := os.Stat(filepath.Join(root, file)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected removal of %s, got %v", file, err)
		}
	}
	for _, file := range kept {
		if _, err := os.Stat(filepath.Join(root, file)); err != nil {
			t.Errorf("lost %s: %v", file, err)
		}
	}
}

func TestProjectDeletionRollbackAndRetry(t *testing.T) {
	db := newRBACTestDB(t)
	root := t.TempDir()
	db.SetAgentConversationDirs("", "", filepath.Join(root, "reduction"), filepath.Join(root, "workspace"))
	p, err := db.CreateProject(&Project{Name: "delete"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := db.CreateConversation("chat", ConversationCreateMeta{ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "workspace", "projects", p.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}

	_, err = db.DeleteProjectRecords(p.ID, func(id string) bool { return id == chat.ID })
	if !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("active chat: %v", err)
	}
	schemaExec(t, db, `CREATE TRIGGER fail_delete BEFORE DELETE ON projects BEGIN SELECT RAISE(ABORT,'fixture'); END`)
	if err := db.DeleteProject(p.ID); err == nil {
		t.Fatal("expected rollback")
	}
	if exists, err := db.ConversationExists(chat.ID); err != nil || !exists {
		t.Fatalf("chat missing after rollback: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	schemaExec(t, db, "DROP TRIGGER fail_delete")

	// Simulate a bad directory mount. Its contents must survive even when the
	// project ID matches, and the durable manifest must survive a server restart.
	projects := filepath.Dir(dir)
	other := filepath.Join(root, "other")
	if err := os.Rename(projects, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, projects); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteProject(p.ID); !errors.Is(err, ErrProjectCleanupPending) {
		t.Fatalf("pending cleanup: %v", err)
	}
	if err := db.retryProjectDeletions(); !errors.Is(err, ErrProjectCleanupPending) {
		t.Fatalf("retry must stay pending while the mount is invalid: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, p.ID)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(projects); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, projects); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewDB(db.DBPath(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.retryProjectDeletions(); err != nil {
		t.Fatalf("retry after reopen: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry did not remove directory: %v", err)
	}
	var pending int
	if err := reopened.QueryRow("SELECT count(*) FROM project_deletion_cleanup").Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("pending jobs %d, err %v", pending, err)
	}
	if err := reopened.DeleteProject("missing"); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("unknown project: %v", err)
	}
}

func TestProjectDeletionGuardsAndRequireProject(t *testing.T) {
	db := newRBACTestDB(t)
	root := t.TempDir()
	// Empty/uninitialized knowledge SQLite file must not trap cleanup in pending retries.
	emptyKnowledge := filepath.Join(root, "uninitialized-knowledge.db")
	if err := os.WriteFile(emptyKnowledge, nil, 0600); err != nil {
		t.Fatal(err)
	}
	db.SetProjectCleanupStores(emptyKnowledge, filepath.Join(root, "c2"))

	p, err := db.CreateProject(&Project{Name: "guarded"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := db.CreateConversation("guarded-chat", ConversationCreateMeta{ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	schemaExec(t, db, `
		INSERT INTO deep_assessments(id,owner_user_id,project_id,name,status,payload,updated_at)
		 VALUES ('da-retry','u1','`+p.ID+`','da','waiting_retry','{}',CURRENT_TIMESTAMP);
		INSERT INTO workflow_runs(id,workflow_id,workflow_version,conversation_id,project_id,status,started_at)
		 VALUES ('wf-hitl','wf',1,'`+chat.ID+`','`+p.ID+`','awaiting_hitl',CURRENT_TIMESTAMP);
	`)
	if err := db.DeleteProject(p.ID); !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("waiting_retry assessment should block deletion, got %v", err)
	}
	schemaExec(t, db, `UPDATE deep_assessments SET status='paused' WHERE id='da-retry'`)
	if err := db.DeleteProject(p.ID); !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("awaiting_hitl workflow should block deletion, got %v", err)
	}
	schemaExec(t, db, `UPDATE workflow_runs SET status='cancelled' WHERE id='wf-hitl'`)
	if err := db.DeleteProject(p.ID); err != nil {
		t.Fatalf("expected clean delete after stopping tasks, got %v", err)
	}

	if err := db.CreateASMTask(&ASMTask{ID: "asm-ghost", ResourceID: "r", ResourceName: "r", Provider: "arl", RemoteTaskID: "1", ProjectID: p.ID, OptionsJSON: "{}", SummaryJSON: "{}", DetailJSON: "{}"}); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("CreateASMTask on deleted project = %v, want ErrProjectNotFound", err)
	}
	if err := db.CreateC2Listener(&C2Listener{ID: "l_ghost", ProjectID: p.ID, Name: "n", Type: "http_beacon", BindHost: "127.0.0.1", BindPort: 8080}); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("CreateC2Listener on deleted project = %v, want ErrProjectNotFound", err)
	}
	if err := db.CreateWebshellConnection(&WebShellConnection{ID: "ws_ghost", ProjectID: p.ID, URL: "http://example.invalid"}); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("CreateWebshellConnection on deleted project = %v, want ErrProjectNotFound", err)
	}
	if err := db.CreateWorkflowRun(&WorkflowRun{ID: "wf_ghost", WorkflowID: "wf", ProjectID: p.ID}); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("CreateWorkflowRun on deleted project = %v, want ErrProjectNotFound", err)
	}
}
