package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	appconfig "datavim/internal/config"
)

func (u *Workbench) connectionForm(original string) {
	values := appconfig.Profile{"driver": "postgresql", "auth": "iam", "port": "5432", "region": "us-east-1"}
	if original != "" {
		for k, v := range u.config.Connections[original] {
			values[k] = v
		}
	}
	name := original
	readonly := strings.Contains(values.Str("options"), "default_transaction_read_only=on")
	var build func()
	build = func() {
		form := tview.NewForm()
		form.AddInputField("Name", name, 42, nil, func(s string) { name = s })
		drivers := []string{"PostgreSQL", "Snowflake"}
		driver := values.Str("driver")
		idx := 0
		if driver == "snowflake" {
			idx = 1
		}
		form.AddDropDown("Engine", drivers, idx, func(_ string, index int) {
			next := []string{"postgresql", "snowflake"}[index]
			if next != values.Str("driver") {
				values["driver"] = next
				build()
			}
		})
		add := func(label, key string) {
			form.AddInputField(label, values.Str(key), 42, nil, func(s string) { values[key] = s })
		}
		switch driver {
		case "postgresql", "postgres":
			authIndex := 0
			if values.Str("auth") != "iam" {
				authIndex = 1
			}
			form.AddDropDown("Authentication", []string{"AWS IAM / SSO", "libpq / .pgpass"}, authIndex, func(_ string, index int) {
				next := []string{"iam", "password"}[index]
				if next != values.Str("auth") {
					values["auth"] = next
					build()
				}
			})
			add("Host", "host")
			add("Port", "port")
			add("Database", "dbname")
			add("Database user", "user")
			if values.Str("auth") == "iam" {
				add("AWS profile", "aws_profile")
				add("AWS region", "region")
			}
			form.AddCheckbox("Read-only session", readonly, func(v bool) { readonly = v })
		case "snowflake":
			add("Saved Snowflake profile", "connection_name")
			add("Connections file (optional)", "connections_file_path")
		}
		form.AddInputField("Enabled schemas (blank = all)", strings.Join(values.Schemas(), ", "), 42, nil, func(s string) { values["enabled_schemas"] = s })
		form.AddButton("Save", func() {
			name = strings.TrimSpace(name)
			fail := func(message string) { form.SetTitle(" " + message + " ") }
			if name == "" {
				fail("Enter a name")
				return
			}
			if _, exists := u.config.Connections[name]; exists && name != original {
				fail("That name already exists")
				return
			}
			p := appconfig.Profile{}
			allowed := []string{}
			switch values.Str("driver") {
			case "postgres", "postgresql":
				allowed = []string{"driver", "auth", "host", "port", "dbname", "user", "aws_profile", "region", "password", "dsn", "sslmode", "options"}
				port, err := strconv.Atoi(values.Str("port"))
				if err != nil || port < 1 || port > 65535 {
					fail("Invalid port")
					return
				}
				if values.Str("auth") == "iam" {
					for _, key := range []string{"host", "dbname", "user", "aws_profile", "region"} {
						if values.Str(key) == "" {
							fail("IAM requires " + key)
							return
						}
					}
				}
			case "snowflake":
				allowed = []string{"driver", "connection_name", "connections_file_path"}
				if values.Str("connection_name") == "" {
					fail("Enter a saved Snowflake profile")
					return
				}
			}
			for _, key := range allowed {
				if v, ok := values[key]; ok && fmt.Sprint(v) != "" {
					p[key] = v
				}
			}
			if schemas := values.Schemas(); len(schemas) > 0 {
				p["enabled_schemas"] = schemas
			}
			if p.Str("driver") == "postgresql" {
				opts := strings.ReplaceAll(p.Str("options"), "-c default_transaction_read_only=on", "")
				if readonly {
					opts += " -c default_transaction_read_only=on"
				}
				p["options"] = strings.TrimSpace(opts)
			}
			old := u.config.Connections[original]
			oldDefault := u.config.Default
			u.config.Connections[name] = p
			if original != "" && original != name {
				delete(u.config.Connections, original)
				if u.config.Default == original {
					u.config.Default = name
				}
			}
			if err := u.config.Save(); err != nil {
				u.config.Default = oldDefault
				delete(u.config.Connections, name)
				if original != "" {
					u.config.Connections[original] = old
				}
				fail("Cannot save: " + err.Error())
				return
			}
			if original != "" && original != name {
				for _, tab := range u.tabs {
					if tab.name == original {
						tab.name = name
						tab.saved.Connection = name
					}
				}
				u.refreshTitle()
				u.queueWorkspaceSave()
			}
			u.showConnections()
		}).AddButton("Cancel", u.showConnections)
		form.SetBorder(true).SetTitle(" Connection · Tab moves between fields ")
		u.dialog(form, 85, 28)
	}
	build()
}
