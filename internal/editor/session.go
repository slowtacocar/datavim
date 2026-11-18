package editor

import (
	"context"

	"github.com/neovim/go-client/nvim"

	"datavim/internal/editorassets"
	"datavim/internal/workspace"
)

func (e *Editor) Start(ctx context.Context, full bool, width, height int) error {
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.cancel = cancel
	e.mu.Unlock()
	args := []string{"--embed", "-n"}
	if !full {
		path, err := editorassets.Install()
		if err != nil {
			return err
		}
		args = append(args, "--clean", "-u", path)
	}
	v, err := nvim.NewChildProcess(nvim.ChildProcessContext(ctx), nvim.ChildProcessArgs(args...), nvim.ChildProcessServe(false), nvim.ChildProcessLogf(func(string, ...any) {}))
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.client = v
	e.mu.Unlock()
	if err = v.RegisterHandler("redraw", func(updates ...[]any) { e.handleRedraw(updates) }); err != nil {
		return err
	}
	v.RegisterHandler("datavim.results", func() {
		if e.results != nil {
			e.results()
		}
	})
	v.RegisterHandler("datavim.clipboard", func(text string) error {
		if e.clipboard != nil {
			e.clipboard(text)
		}
		return nil
	})
	v.RegisterHandler("datavim.clipboard.read", func() (*string, error) {
		if e.clipboardRead != nil {
			if text, ok := e.clipboardRead(); ok {
				return &text, nil
			}
		}
		return nil, nil
	})
	v.RegisterHandler("datavim.buffer", func(lines []string, filename string, row, col int, modified bool, revision int) {
		if e.changed != nil {
			e.changed(workspace.BufferSnapshot{Lines: lines, Filename: filename, Cursor: [2]int{row, col}, Modified: modified, Revision: revision})
		}
	})
	go func() {
		v.Serve()
		if ctx.Err() == nil && e.exited != nil {
			e.exited()
		}
	}()
	w := max(1, width)
	h := max(1, height)
	if err = v.AttachUI(w, h, map[string]any{"rgb": true, "ext_linegrid": true}); err != nil {
		return err
	}
	lines := make([][]byte, len(e.initial.Lines))
	for i, line := range e.initial.Lines {
		lines[i] = []byte(line)
	}
	if len(lines) == 0 {
		lines = [][]byte{[]byte("")}
	}
	if e.initial.Filename != "" {
		if err = v.SetBufferName(0, e.initial.Filename); err != nil {
			return err
		}
	}
	if err = v.SetBufferLines(0, 0, -1, true, lines); err != nil {
		return err
	}
	if err = v.Command("setlocal filetype=sql nomodified"); err != nil {
		return err
	}
	if e.initial.Modified {
		v.Command("setlocal modified")
	}
	if e.initial.Cursor[0] > 0 {
		v.SetWindowCursor(0, [2]int{min(e.initial.Cursor[0], len(lines)), max(0, e.initial.Cursor[1])})
	}
	if err = v.ExecLua(`
      local function snapshot()
        if vim.bo.buftype ~= '' then return end
        local pos=vim.api.nvim_win_get_cursor(0)
        vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1
        vim.rpcnotify(1,'datavim.buffer',vim.api.nvim_buf_get_lines(0,0,-1,false),vim.api.nvim_buf_get_name(0),pos[1],pos[2],vim.bo.modified,vim.g.datavim_snapshot_revision)
      end
      local pending=false
      local group=vim.api.nvim_create_augroup('DatavimWorkspace',{clear=true})
      vim.api.nvim_create_autocmd({'TextChanged','TextChangedI','TextChangedP','InsertLeave','BufEnter','BufFilePost'}, {group=group,callback=function()
        if pending then return end
        pending=true
        vim.defer_fn(function() pending=false; snapshot() end,300)
      end})
      vim.api.nvim_create_autocmd({'BufLeave','VimLeavePre'},{group=group,callback=snapshot})
    `, nil); err != nil {
		return err
	}
	e.mu.Lock()
	e.ready = true
	e.width = w
	e.height = h
	e.mu.Unlock()
	if e.redraw != nil {
		e.redraw()
	}
	return nil
}
func (e *Editor) Snapshot() (workspace.BufferSnapshot, error) {
	var state workspace.BufferSnapshot
	err := e.Client().ExecLua(`vim.g.datavim_snapshot_revision=(vim.g.datavim_snapshot_revision or 0)+1; return {lines=vim.api.nvim_buf_get_lines(0,0,-1,false),filename=vim.api.nvim_buf_get_name(0),cursor=vim.api.nvim_win_get_cursor(0),modified=vim.bo.modified,revision=vim.g.datavim_snapshot_revision}`, &state)
	return state, err
}
func (e *Editor) Close() {
	e.mu.RLock()
	cancel := e.cancel
	e.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if v := e.Client(); v != nil {
		v.Close()
	}
}
func (e *Editor) Client() *nvim.Nvim { e.mu.RLock(); defer e.mu.RUnlock(); return e.client }
func (e *Editor) Ready() bool        { e.mu.RLock(); defer e.mu.RUnlock(); return e.ready }
