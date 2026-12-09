# VHS tape for recording dumpster demo GIF & MP4
# Run: vhs docs/demo.tape

Output docs/demo.gif
Output docs/demo.mp4

Set Shell "bash"
Set FontSize 16
Set Width 1100
Set Height 640
Set Padding 18
Set Framerate 24
Set Theme "Catppuccin Mocha"
Set WindowBar Colorful
Set BorderRadius 10
Set TypingSpeed 60ms

Hide
Type 'export PATH="$PWD/bin:$PATH" HOME=/tmp/dumpster-demo PS1="$ "'
Enter
Type "mkdir -p /tmp/dumpster-demo/dumps && clear"
Enter
Sleep 300ms
Show

Sleep 400ms
Type "dumpster --demo"
Sleep 400ms
Enter
Sleep 1.1s

# Pick the 'sales' database
Down
Sleep 700ms

# Move to Tables pane and select customers, invoices, and products (skipping 9.1 GB audit_logs)
Right
Sleep 450ms
Space
Sleep 350ms
Down
Sleep 250ms
Space
Sleep 350ms
Down
Sleep 300ms
Down
Sleep 300ms
Space
Sleep 750ms

# Peek at Dump Options modal
Type "o"
Sleep 1.2s
Down
Sleep 400ms
Escape
Sleep 500ms

# Open Dump Preview & Equivalent Command
Type "d"
Sleep 2.4s

# Start the dump and watch live progress + log
Enter
Sleep 3.2s

# Hold briefly on completion banner, then return
Enter
Sleep 600ms

# Switch context to PostgreSQL via K9s-style :ctx command
Type ":ctx"
Sleep 400ms
Enter
Sleep 900ms
Down
Sleep 400ms
Enter
Sleep 1.6s

Hide
Type "q"
Type "rm -rf /tmp/dumpster-demo"
Enter
