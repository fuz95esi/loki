# Loki

A lightweight macOS Menu Bar curfew app. At your scheduled bedtime, Loki locks your screen and keeps it locked until morning—no heavy Screen Time lag, no sleeping your Mac.

## Install

1. Copy `Loki.app` into `/Applications`.
2. Open **Loki** from Applications.
3. On first launch, set your curfew hours (default **22:00 – 06:00**) and have someone else (like your partner) enter a **PIN**.

Loki will tuck itself into your macOS Menu Bar (crescent moon icon) and start automatically when you log in.

## How It Works

* **5 minutes before curfew:** You get a notification to save your work.
* **At curfew start:** Loki immediately triggers the macOS Lock Screen (`⌃⌘Q` style).
* **If you log back in during curfew:** A 20-second countdown prompt appears. Enter the PIN to unlock for the rest of the night, or the screen locks again.
* **PIN-protected controls:** Changing the schedule, pausing curfew, quitting, or uninstalling all require the PIN—even during the day.

## Uninstall

Click the **Loki** icon in the Menu Bar → **Uninstall (PIN Required)...** and enter the PIN. Loki removes its config, unloads its login agent, and moves `Loki.app` to Trash.

## Forgot Your PIN?

* **In the app (24-hour escape hatch):** Open **Open Settings...** from the Menu Bar and click **Start 24h Emergency Unlock**. After 24 hours, you can reset the PIN or uninstall Loki without the old PIN. (Does not bypass tonight's curfew.)

<details>
<summary>Spoiler: Manual Terminal uninstall (click to reveal)</summary>

Run these three lines in Terminal to stop and remove Loki manually:

```bash
launchctl bootout gui/$(id -u) ~/Library/LaunchAgents/com.loki.app.plist
rm -f ~/Library/LaunchAgents/com.loki.app.plist
rm -rf ~/Library/Application\ Support/Loki
```

Then drag `Loki.app` from `/Applications` to the Trash.

</details>
