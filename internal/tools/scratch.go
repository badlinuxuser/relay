package tools

import (
	"fmt"
	"os"

	"relay/internal/provider"
)

// The scratch folder of a session is the agent's own place for files: notes, plans, intermediate data
// and the context that Relay saves when the conversation is moved to a new internal session. It is
// outside the workspace (nothing there ends up in the user's project), private to one session and
// deleted together with it. These tools are the file tools of the workspace, pointed at that folder.

// scratchTool is a file tool with another name, another description and no approval: the agent
// writes to its own folder without asking.
type scratchTool struct {
	Tool
	name, desc string
}

func (s scratchTool) Spec() provider.ToolSpec {
	sp := s.Tool.Spec()
	sp.Name, sp.Description = s.name, s.desc
	return sp
}

func (s scratchTool) NeedsApproval() bool { return false }

// ScratchTools returns scratch_list, scratch_read, scratch_write and scratch_edit for the folder dir.
// It returns nothing when dir is empty or cannot be made.
func ScratchTools(dir string) []Tool {
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	where := fmt.Sprintf(" The paths are relative to your scratch folder (%s), which is private to this session and is deleted with it.", dir)
	return []Tool{
		scratchTool{&listDir{ws: dir}, "scratch_list", "List files and folders in your scratch folder (folders end with /)." + where},
		scratchTool{&readFile{ws: dir}, "scratch_read", "Read a text file from your scratch folder. Returns numbered lines; use offset (1-based line) and limit for large files." + where},
		scratchTool{&writeFile{ws: dir}, "scratch_write", "Write a text file in your scratch folder (folders are made as needed). For notes, plans and data that you may need later, also after the conversation is moved to a new internal session." + where},
		scratchTool{&editFile{ws: dir}, "scratch_edit", "Replace an exact, unique piece of text in a file of your scratch folder. old_text must occur exactly once." + where},
	}
}
