# Records the GIF of the README and the home page. Run it with: task demo:planner
Output internal/server/web/static/planner.gif

Require planner

Set Shell bash
Set Theme "GitHub Dark"
Set FontSize 18
Set Width 1200
Set Height 720
Set Padding 20
Set Framerate 20
Set TypingSpeed 60ms

# Only use a new directory, not the files and logins of whoever records this.
Hide
Type "export HOME=$(mktemp -d) && cd && clear"
Enter
Sleep 500ms
Show

Type "planner init"
Sleep 300ms
Enter
Sleep 1.5s

Type `planner tasks add "Call Mom +Family @phone" --due tomorrow`
Sleep 300ms
Enter
Sleep 1.5s

Type "planner"
Sleep 300ms
Enter
Sleep 2.5s

# Complete a task.
Tab
Sleep 1s
Down@400ms 2
Sleep 500ms
Type "x"
Sleep 2.5s
