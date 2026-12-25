# Editor support

The language server is `alloyc lsp`: diagnostics as you type, hover, go to
definition, find references, document symbols, completion, signature help,
rename and formatting. Build `alloyc` (see [../README.md](../README.md)) and
put it on your `PATH` first.

## VS Code

```sh
alloyc vscode                 # or -code cursor, -code codium
```

then reload the window. The extension runs the `alloyc` that installed it; the
setting `alloy.serverPath` names another one. After updating `alloyc` in the
same place, reload the window; to update the extension too, run the command
again.

Without a `code` command, `alloyc vscode -o alloy.vsix` writes the extension to
a file for "Extensions: Install from VSIX...". In a remote or container window,
run either in that window's terminal.

The extension, [vscode/](vscode/), is plain JavaScript with no dependencies.

## Vim and Neovim

For highlighting and indentation, add [vim/](vim/) to the runtime path:

```vim
set runtimepath^=/path/to/alloy/lang/editors/vim
```

For the language server in Neovim, also load [nvim/alloy.lua](nvim/alloy.lua):

```vim
luafile /path/to/alloy/lang/editors/nvim/alloy.lua
```

## Limits

- The server looks at the package of the open file and what it imports, so
  renaming something in a library doesn't see the programs that use it.
- A rename that would bring new errors is refused.
- There is no tree-sitter grammar yet.
