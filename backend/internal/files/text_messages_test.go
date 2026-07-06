package files

import (
	"errors"
	"os"
	"testing"
)

func TestTextMessagesCreateListAndDelete(t *testing.T) {
	svc := New(t.TempDir())

	first, err := svc.CreateTextMessage(" 第一条共享消息\n")
	if err != nil {
		t.Fatalf("CreateTextMessage first: %v", err)
	}
	second, err := svc.CreateTextMessage("第二条共享消息")
	if err != nil {
		t.Fatalf("CreateTextMessage second: %v", err)
	}

	messages, err := svc.ListTextMessages()
	if err != nil {
		t.Fatalf("ListTextMessages: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("len(messages) = %d, want 2", len(messages))
	}
	if messages[0].ID != second.ID || messages[1].ID != first.ID {
		t.Fatalf("messages are not newest first: got IDs %q, %q", messages[0].ID, messages[1].ID)
	}
	if messages[1].Content != "第一条共享消息" {
		t.Fatalf("stored content = %q, want trimmed text", messages[1].Content)
	}

	reopened := New(svc.root)
	persisted, err := reopened.ListTextMessages()
	if err != nil {
		t.Fatalf("ListTextMessages after reopen: %v", err)
	}
	if len(persisted) != 2 {
		t.Fatalf("persisted len = %d, want 2", len(persisted))
	}

	if err := reopened.DeleteTextMessage(first.ID); err != nil {
		t.Fatalf("DeleteTextMessage: %v", err)
	}
	remaining, err := reopened.ListTextMessages()
	if err != nil {
		t.Fatalf("ListTextMessages after delete: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != second.ID {
		t.Fatalf("remaining messages = %+v, want only second message", remaining)
	}
}

func TestTextMessagesRejectInvalidInput(t *testing.T) {
	svc := New(t.TempDir())

	if _, err := svc.CreateTextMessage(" \n\t "); err == nil {
		t.Fatal("CreateTextMessage blank text succeeded, want error")
	}
	if _, err := svc.CreateTextMessage(string(make([]byte, maxTextMessageBytes+1))); err == nil {
		t.Fatal("CreateTextMessage oversized text succeeded, want error")
	}
	if err := svc.DeleteTextMessage("missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("DeleteTextMessage missing err = %v, want os.ErrNotExist", err)
	}
}
