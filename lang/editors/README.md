# Editor support

The language server is `alloyc lsp`: diagnostics as you type, hover, go to
definition, find references, document symbols, completion, signature help,
rename and formatting. Build `alloyc` (see [../README.md](../README.md)) and
put it on your `PATH` first.

## VS Code

[vscode/](vscode/) is an extension in plain JavaScript with no dependencies, so
there is nothing to build. To install it, link the folder into the extensions
directory and restart VS Code:

```sh
ln -s "$PWD/lang/editors/vscode" ~/.vscode/extensions/alloy.alloy-lang-0.1.0
```

(For a remote or container session the directory is
`~/.vscode-server/extensions`.) If `alloyc` isn't on the path VS Code sees, set
`alloy.serverPath` in the settings.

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
