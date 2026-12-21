//go:build blackbox

// This file registers all agent factories by importing the agent packages.
// Without these blank imports, core.CreateAgent would return "unknown agent".
// Each import triggers the package's init() function which calls core.RegisterAgent.
package helper

import (
	_ "github.com/SeaMiCloud/ai-npc/agent/claudecode"
	_ "github.com/SeaMiCloud/ai-npc/agent/codex"
	_ "github.com/SeaMiCloud/ai-npc/agent/cursor"
	_ "github.com/SeaMiCloud/ai-npc/agent/gemini"
	_ "github.com/SeaMiCloud/ai-npc/agent/opencode"
	_ "github.com/SeaMiCloud/ai-npc/agent/qoder"
)
