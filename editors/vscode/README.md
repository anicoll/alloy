# Alloy for VS Code

Highlighting and IntelliSense for `.alloy` files: errors as you type,
completion, hover, signature help, go to definition, find references, rename,
outline and formatting. All of it comes from the compiler, by `alloyc lsp`.

Find references leaves out what is written in an arm of a shape pattern, such
as `s struct`, that no type in the program takes: such an arm isn't checked. A
rename of a name written there is refused.

`alloyc vscode` installs it. The extension runs the `alloyc` that installed it;
the setting `alloy.serverPath` names another one.
