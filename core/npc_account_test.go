package core

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestNPCSwitchPreservesLegacyToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	starts := make(chan npcFixtureStart, 4)
	m := newNPCFixture(t, path, starts)
	key := npcFixtureKey
	cfg := NPCSettingsUpdate{Enabled: true, ServerAddr: "nps.example.com:8024", Transport: "kcp", VKey: &key}
	legacy := npcFixtureStart{cfg.ServerAddr, key, cfg.Transport, 59900}
	if _, err := m.Update(cfg); err != nil {
		t.Fatal(err)
	}
	waitNPCFixture(t, starts, legacy)
	account := true
	cfg.Account = &account
	cfg.VKey = nil
	if _, err := m.Update(cfg); err == nil {
		t.Fatal("unpaired account")
	}
	cfg.device = "private-device-key"
	status, err := m.Update(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(status)
	if strings.Contains(string(data), key) || strings.Contains(string(data), cfg.device) || !status.Paired {
		t.Fatal("credential exposure or missing pairing")
	}
	cloud := npcFixtureStart{accountHost, cfg.device, "account", 59900}
	waitNPCFixture(t, starts, cloud)
	cfg.AccountHost = "another.example.org"
	cfg.device = ""
	if _, err := m.Update(cfg); err == nil {
		t.Fatal("existing credential must not be sent to another host")
	}
	cfg.AccountHost = ""
	m.Close()
	m = newNPCFixture(t, path, starts)
	m.StartSaved()
	waitNPCFixture(t, starts, cloud)
	account = false
	cfg.device = ""
	if _, err := m.Update(cfg); err != nil {
		t.Fatal(err)
	}
	waitNPCFixture(t, starts, legacy)
}
