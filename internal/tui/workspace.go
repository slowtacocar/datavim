package tui

import (
	"datavim/internal/workspace"
)

func (u *Workbench) workspaceSnapshot() workspace.Workspace {
	state := workspace.Workspace{Version: 1}
	if u.workspaceTab != nil {
		state.Active = u.saved.ID
	}
	for _, t := range u.tabs {
		saved := t.saved
		saved.Connection = t.name
		saved.Buffer.Lines = append([]string(nil), saved.Buffer.Lines...)
		state.Tabs = append(state.Tabs, saved)
	}
	return state
}
func (u *Workbench) queueWorkspaceSave() {
	if u.workspaceErr != nil || u.workspace == nil {
		return
	}
	u.workspaceRevision++
	save := workspaceSave{u.workspaceSnapshot(), u.workspaceRevision}
	select {
	case u.saves <- save:
	default:
		select {
		case <-u.saves:
		default:
		}
		u.saves <- save
	}
}
func (u *Workbench) saveWorkspaceOnExit() error {
	if u.workspaceErr != nil {
		return u.workspaceErr
	}
	for _, t := range u.tabs {
		u.captureTab(t)
	}
	u.workspaceRevision++
	return u.workspace.Save(u.workspaceSnapshot(), u.workspaceRevision)
}
func (u *Workbench) saveLoop() {
	for {
		select {
		case <-u.ctx.Done():
			return
		case save := <-u.saves:
			if err := u.workspace.Save(save.state, save.revision); err != nil {
				u.post(func() {
					if u.workspaceTab != nil {
						u.status.SetText(" Workspace autosave failed: " + err.Error())
					}
				})
			}
		}
	}
}

type workspaceSave struct {
	state    workspace.Workspace
	revision uint64
}
