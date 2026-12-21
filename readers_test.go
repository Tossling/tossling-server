package main

import (
	"testing"

	"heckel.io/ntfy/v2/user"
)

func TestReaderOnlyReadsItsChannels(t *testing.T) {
	m, _ := deviceManager(t)
	token, err := addReader(m, "screen", []string{"monitoring", "relay_1"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := m.AuthenticateToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name == deviceUser || u.Role != user.RoleUser {
		t.Fatalf("the reader is %s with role %s", u.Name, u.Role)
	}
	for _, topic := range []string{"monitoring", "relay_1"} {
		if err := m.Authorize(u, topic, user.PermissionRead); err != nil {
			t.Errorf("read %s: %v", topic, err)
		}
		if err := m.Authorize(u, topic, user.PermissionWrite); err == nil {
			t.Errorf("the reader writes to %s", topic)
		}
	}
	for _, topic := range []string{"mac", "claude", "other", "monitoring2", "relayX1", "tossling-room", "tossy-room"} {
		for _, permission := range []user.Permission{user.PermissionRead, user.PermissionWrite} {
			if err := m.Authorize(u, topic, permission); err == nil {
				t.Errorf("the reader has %s on %s", permission, topic)
			}
		}
	}
}

func TestReaderRefusesRoomsAndPatterns(t *testing.T) {
	m, _ := deviceManager(t)
	for _, topic := range []string{"*", "mon*", "tossling-room", "tossy-room", "setup", "a,b", ""} {
		if _, err := addReader(m, "screen", []string{"monitoring", topic}); err == nil {
			t.Errorf("a reader of %q was created", topic)
		}
	}
	if _, err := addReader(m, "screen", nil); err == nil {
		t.Error("a reader without channels was created")
	}
	if _, err := addReader(m, "a b", []string{"monitoring"}); err == nil {
		t.Error("a reader with a space in its name was created")
	}
	if all, err := readers(m); err != nil || len(all) != 0 {
		t.Fatalf("readers after refusals: %v, %v", all, err)
	}
}

func TestRemovedReaderIsCutOff(t *testing.T) {
	m, _ := deviceManager(t)
	token, err := addReader(m, "screen", []string{"monitoring"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := addReader(m, "screen", []string{"other"}); err == nil {
		t.Fatal("a second reader took the same name")
	}
	all, err := readers(m)
	if err != nil || len(all) != 1 || all[0].Name != "screen" || len(all[0].Topics) != 1 || all[0].Topics[0] != "monitoring" || !all[0].LastUsed.IsZero() {
		t.Fatalf("readers = %+v, %v", all, err)
	}
	if err := removeReader(m, "screen"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AuthenticateToken(token); err == nil {
		t.Fatal("the token of a removed reader still works")
	}
	if err := removeReader(m, "screen"); err == nil {
		t.Fatal("a missing reader was removed")
	}
}
