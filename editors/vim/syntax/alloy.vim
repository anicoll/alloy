" Vim syntax for Alloy (.alloy)
if exists('b:current_syntax') | finish | endif

syn keyword alloyStatement break continue defer go return scope
syn keyword alloyConditional if else switch match select
syn keyword alloyRepeat for range
syn keyword alloyLabel case default
syn keyword alloyDecl func type struct enum interface const var package import map chan
syn keyword alloyModifier mut own extern
syn keyword alloyType bool byte error float32 float64 int int8 int16 int32 int64 rune string
syn keyword alloyType uint uint8 uint16 uint32 uint64 any comparable ordered number
syn keyword alloyType Option Result Task Mutex Atomic Chan Map Gen
syn keyword alloyConstant true false None iota
syn keyword alloyVariant Some Ok Err
syn match alloyBuiltin "\<\(append\|box\|cap\|close\|copy\|delete\|len\|make\|max\|min\|move\|panic\|print\|println\|replace\|swap\|unpredictable\)\ze\s*("

syn match alloyNumber "\<\(0[xX][0-9a-fA-F_]\+\|0[bB][01_]\+\|0[oO][0-7_]\+\|\d[0-9_]*\(\.\d*\)\=\([eE][+-]\=\d\+\)\=\)\>"
syn match alloyEscape contained "\\\([abfnrtv\\'\"]\|\o\{3}\|x\x\{2}\|u\x\{4}\|U\x\{8}\)"
syn match alloyFormat contained "%[-+# 0]*[0-9*]*\(\.[0-9*]\+\)\=[vTtbcdoqxXUeEfFgGsp%]"
syn region alloyString start=+"+ skip=+\\\\\|\\"+ end=+"+ oneline contains=alloyEscape,alloyFormat
syn region alloyRune start=+'+ skip=+\\\\\|\\'+ end=+'+ oneline contains=alloyEscape
syn region alloyRawString start=+`+ end=+`+ contains=alloyFormat
syn keyword alloyTodo contained TODO FIXME XXX BUG
syn region alloyComment start="//" end="$" contains=alloyTodo,@Spell
syn region alloyComment start="/\*" end="\*/" contains=alloyTodo,@Spell fold
syn region alloyBlock start="{" end="}" transparent fold

hi def link alloyStatement Statement
hi def link alloyConditional Conditional
hi def link alloyRepeat Repeat
hi def link alloyLabel Label
hi def link alloyDecl Keyword
hi def link alloyModifier StorageClass
hi def link alloyType Type
hi def link alloyConstant Constant
hi def link alloyVariant Function
hi def link alloyBuiltin Function
hi def link alloyNumber Number
hi def link alloyEscape SpecialChar
hi def link alloyFormat SpecialChar
hi def link alloyString String
hi def link alloyRune Character
hi def link alloyRawString String
hi def link alloyTodo Todo
hi def link alloyComment Comment

syn sync ccomment alloyComment
let b:current_syntax = 'alloy'
