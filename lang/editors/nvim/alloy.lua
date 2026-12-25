-- Alloy for Neovim 0.8 or later. Put lang/editors/vim on the runtime path for
-- highlighting and indentation, and this file in your configuration (or
-- ":luafile" it) to start the language server.
vim.filetype.add({ extension = { alloy = 'alloy' } })

vim.api.nvim_create_autocmd('FileType', {
  pattern = 'alloy',
  callback = function(args)
    local file = vim.api.nvim_buf_get_name(args.buf)
    vim.lsp.start({
      name = 'alloyc',
      cmd = { 'alloyc', 'lsp' },
      root_dir = vim.fs.dirname(file),
    })
    -- Format on save.
    vim.api.nvim_create_autocmd('BufWritePre', {
      buffer = args.buf,
      callback = function() vim.lsp.buf.format({ timeout_ms = 2000 }) end,
    })
  end,
})
