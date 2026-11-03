-- Lightweight snapshot of the user's editor configuration. No lazy.nvim,
-- language servers, project indexing, file tree, sessions, or AI integrations.
local root = vim.fn.fnamemodify(debug.getinfo(1, "S").source:sub(2), ":p:h")
vim.opt.runtimepath:prepend(root)
for _, plugin in ipairs({ "which-key.nvim", "nvim-autopairs", "mini.surround",
    "modus-themes.nvim", "lualine.nvim", "mini.bufremove", "blink.cmp" }) do
  vim.opt.runtimepath:append(root .. "/vendor/" .. plugin)
end

vim.g.mapleader = " "
vim.g.maplocalleader = " "
require("config.options")
-- Scratch consoles do not need on-disk undo files.
vim.opt.undofile = false
require("config.keymaps")

require("modus-themes").setup({ style = "modus_vivendi", transparent = false, dim_inactive = false })
vim.cmd.colorscheme("modus_vivendi")
require("nvim-autopairs").setup({ check_ts = false })
require("mini.surround").setup()
require("mini.bufremove").setup()
require("blink.cmp").setup({
  keymap = {
    preset = "default",
    ["<Up>"] = { "select_prev", "fallback" },
    ["<Down>"] = { "select_next", "fallback" },
    ["<Tab>"] = { "accept", "snippet_forward", "fallback" },
    ["<S-Tab>"] = { "snippet_backward", "fallback" },
    ["<CR>"] = { "fallback" },
  },
  sources = { default = { "buffer" } },
  fuzzy = { implementation = "lua" },
  completion = { documentation = { auto_show = false } },
  signature = { enabled = false },
})
require("which-key").setup({
  preset = "helix",
  spec = { { "<leader>b", group = "buffer" } },
  icons = { mappings = false },
})
require("lualine").setup({
  options = { theme = "auto", globalstatus = true, icons_enabled = false,
    section_separators = "", component_separators = "|" },
  sections = {
    lualine_a = { "mode" }, lualine_b = {}, lualine_c = { { "filename", unnamed = "SQL console" } },
    lualine_x = { "filetype" }, lualine_y = { "progress" }, lualine_z = { "location" },
  },
})

local map = vim.keymap.set
-- Retain buffer editing keys without pulling in a file/tab management plugin.
map("n", "L", "<cmd>bnext<CR>", { desc = "Next buffer" })
map("n", "H", "<cmd>bprevious<CR>", { desc = "Previous buffer" })
map("n", "]b", "<cmd>bnext<CR>", { desc = "Next buffer" })
map("n", "[b", "<cmd>bprevious<CR>", { desc = "Previous buffer" })
map("n", "<leader>w", function()
  if vim.bo.modified and vim.bo.buftype == "" and vim.api.nvim_buf_get_name(0) ~= "" then
    vim.cmd.write()
  end
  require("mini.bufremove").delete(0, false)
end, { desc = "Save & close buffer" })
map("n", "<leader>W", function() require("mini.bufremove").delete(0, true) end,
  { desc = "Delete buffer (force, discard changes)" })

-- nvim --embed has an RPC channel in place of a terminal. Send clipboard text
-- to the host TUI so OSC 52 reaches the real terminal, including over SSH.
local function copy(lines, register_type)
  local text = table.concat(lines, "\n") .. (register_type == "V" and "\n" or "")
  vim.rpcnotify(1, "datavim.clipboard", text)
end
function _G.DatavimCopy(kind)
  local save = vim.fn.getreginfo('"')
  vim.cmd.normal({ args = { "`[" .. (kind == "line" and "V" or "v") .. "`]y" }, bang = true })
  copy(vim.fn.getreg('"', 1, true), vim.fn.getregtype('"'))
  vim.fn.setreg('"', save)
end
map("n", "<leader>y", function()
  vim.go.operatorfunc = "v:lua.DatavimCopy"
  return "g@"
end, { expr = true, desc = "Copy via OSC 52" })
map("n", "<leader>yy", "<leader>y_", { remap = true, desc = "Copy line via OSC 52" })
map("x", "<leader>y", function()
  local save = vim.fn.getreginfo('"')
  local saved_z = vim.fn.getreginfo("z")
  vim.cmd.normal({ args = { '"zy' }, bang = true })
  copy(vim.fn.getreg("z", 1, true), vim.fn.getregtype("z"))
  vim.fn.setreg("z", saved_z)
  vim.fn.setreg('"', save)
end, { desc = "Copy selection via OSC 52" })

-- Navigation stays in Neovim when a split exists in that direction; otherwise
-- moving down leaves the editor for the results pane. Insert-mode C-j/C-k are
-- deliberately untouched.
for key, direction in pairs({ j = "j", k = "k" }) do
  map("n", "<C-" .. key .. ">", function()
    if vim.fn.winnr(direction) ~= vim.fn.winnr() then
      vim.cmd.wincmd(direction)
    elseif direction == "j" then
      vim.rpcnotify(1, "datavim.results")
    end
  end, { desc = direction == "j" and "Go down / results" or "Go to upper window" })
end
