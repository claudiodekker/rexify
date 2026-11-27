package bridge

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// projectName returns the name of the Git repository dir belongs to, or the folder's own name outside Git.
//
// Every worktree of a repository belongs to the project of its main checkout.
func projectName(dir string) string {
	output, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return filepath.Base(dir)
	}

	common := strings.TrimSpace(string(output))

	if filepath.Base(common) == ".git" {
		return filepath.Base(filepath.Dir(common))
	}

	return strings.TrimSuffix(filepath.Base(common), ".git")
}

// sessionView is the part of a Rex session's view that tells where a project's programs are.
type sessionView struct {
	// Windows are the session's tabs.
	Windows []struct {
		// Label names the tab's project.
		Label string `json:"label"`

		// Layers are the tab's layers, the tiled layer first.
		Layers []struct {
			// Layout is the tree of splits of the layer, or nil when it is empty.
			Layout *struct {
				// BlockID is the block that fills the layer, when it holds just one.
				BlockID string `json:"block_id"`

				// Split divides the layer, when it holds more than one block.
				Split *struct {
					// SplitID is the split's ID.
					SplitID string `json:"split_id"`
				} `json:"split"`
			} `json:"layout"`

			// Blocks are the layer's programs.
			Blocks []struct{} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

// projectTab is where a new program goes in a project's tab.
type projectTab struct {
	// anchorID is the block or split that fills the tab's tiled layer, so a new program goes beside all of them.
	anchorID string

	// programs is how many programs the tiled layer holds.
	programs int
}

// tab returns the project's tab, if the session has one with programs in it.
func (v sessionView) tab(project string) (projectTab, bool) {
	for _, window := range v.Windows {
		if window.Label != project || len(window.Layers) == 0 || window.Layers[0].Layout == nil {
			continue
		}

		layer := window.Layers[0]
		tab := projectTab{anchorID: layer.Layout.BlockID, programs: len(layer.Blocks)}

		if layer.Layout.Split != nil {
			tab.anchorID = layer.Layout.Split.SplitID
		}

		return tab, true
	}

	return projectTab{}, false
}
