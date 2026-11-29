# Rendered by demo/record.sh, which sets DEMO_VAULT and a throwaway mise.
Output docs/demo.gif

Require mise
Require obsidian-mise

Set Shell bash
Set FontSize 18
Set Width 1200
Set Height 560
Set Padding 24
Set Theme "Catppuccin Mocha"
Set TypingSpeed 40ms

# MISE_QUIET hides mise's own progress and its lockfile check, which lists
# every plugin for every platform; what is left is the sync's output.
Hide
Type `export MISE_QUIET=1 && cd "$DEMO_VAULT" && export PS1='\[\e[1;35m\]My Vault\[\e[0m\] $ ' && clear`
Enter
Show

Type "cat mise.toml"
Sleep 400ms
Enter
Sleep 3s

Type "mise install"
Sleep 400ms
Enter
Wait+Screen@60s /Reload Obsidian/
Sleep 3s

Type "ls .obsidian/plugins"
Sleep 400ms
Enter
Sleep 2s

Type "cat .obsidian/community-plugins.json"
Sleep 400ms
Enter
Sleep 3s

Hide
Type "clear"
Enter
Show

Type "mise use obsidian:dataview@0.5.68"
Sleep 400ms
Enter
Wait+Screen@60s /Reload Obsidian/
Sleep 4s
