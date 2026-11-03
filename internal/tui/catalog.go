package tui

import (
	"os"
	"path/filepath"
	"time"

	appconfig "datavim/internal/config"
	"datavim/internal/database"
)

func (u *Workbench) storeCatalogSnapshot(key string, snapshot database.CatalogSnapshot) {
	for name, k := range u.catalogKeys {
		if k != key {
			continue
		}
		old, exists := u.catalogByName[name]
		if !exists || snapshot.Revision >= old.Revision {
			u.catalogByName[name] = snapshot
		}
	}
	if request := u.pendingEdit; request != nil && u.catalogKeys[request.tab.name] == key {
		request.snapshot = snapshot
		if snapshot.Auth.Waiting && request.status != nil {
			request.status.SetText("AWS sign-in required · F3 copies URL · F4 cancels\nCode: " + snapshot.Auth.Code + "\n" + snapshot.Auth.URL)
		}
		if !snapshot.FetchedAt.IsZero() {
			u.pendingEdit = nil
			u.presentTableEdit(request, snapshot)
		} else if snapshot.Err != "" {
			u.closeDialog()
			request.tab.status.SetText("Metadata unavailable: " + snapshot.Err)
		}
	}
}

func (u *Workbench) closePendingEdit() {
	if request := u.pendingEdit; request != nil && request.snapshot.Auth.Waiting {
		u.catalogs.Cancel(request.key)
	}
	u.pendingEdit = nil
}
func (u *Workbench) ensureCatalog(name string, force bool) {
	profile, ok := u.config.Connections[name]
	if !ok {
		return
	}
	copy := appconfig.Profile{}
	for k, v := range profile {
		copy[k] = v
	}
	u.workers.Add(1)
	go func() {
		defer u.workers.Done()
		resolved, key, err := database.CatalogProfile(copy)
		if err != nil {
			u.post(func() {
				if request := u.pendingEdit; request != nil && request.tab.name == name {
					u.closeDialog()
					request.tab.status.SetText("Metadata unavailable: " + err.Error())
				}
				if f := u.relationPicker; f != nil && f.connection == name {
					f.status.SetText("Metadata error: " + err.Error() + " · Ctrl+R retries")
				}
				if p := u.tablePicker; p != nil {
					if c := p.connections[name]; c != nil {
						c.snapshot.Err = err.Error()
						p.updateInfo()
						p.updateStatus()
					}
				}
			})
			return
		}
		u.post(func() {
			if u.catalogKeys[name] != key {
				delete(u.catalogByName, name)
			}
			u.catalogKeys[name] = key
			if request := u.pendingEdit; request != nil && request.tab.name == name {
				request.key = key
			}
			if f := u.relationPicker; f != nil && f.connection == name {
				f.key = key
			}
			if p := u.tablePicker; p != nil {
				if c := p.connections[name]; c != nil {
					if c.key != "" && c.key != key {
						c.updated = false
						c.snapshot = database.CatalogSnapshot{}
					}
					c.key = key
				}
			}
		})
		u.catalogs.Refresh(u.ctx, key, resolved, force, func(snapshot database.CatalogSnapshot) {
			u.post(func() {
				u.storeCatalogSnapshot(key, snapshot)
				if f := u.relationPicker; f != nil && f.key == key {
					f.update(snapshot)
				}
				if p := u.tablePicker; p != nil {
					for _, name := range p.names {
						if p.connections[name].key == key {
							p.update(name, snapshot)
						}
					}
				}
			})
		})
	}()
}
func (u *Workbench) catalogLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-ticker.C:
			u.post(func() {
				for _, name := range u.config.Names() {
					u.ensureCatalog(name, false)
				}
			})
		}
	}
}
func defaultCatalogCache() *database.CatalogCache {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return database.NewCatalogCache(filepath.Join(dir, "datavim", "catalog"))
}
