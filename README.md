<h1><img src="resources/icon.png" alt="Loki" width="80" align="absmiddle" />&nbsp; Loki</h1>

A lightweight macOS Menu Bar curfew app, built as an alternative to Apple's Screen Time app—which I found caused horrible prolonged CPU spikes when unlocking. At your scheduled bedtime, Loki simply triggers the macOS Lock Screen and keeps it locked until morning, without sleeping your Mac.

## Install

1. Copy `Loki.app` into `/Applications`.
2. Open **Loki** from Applications.
3. On first launch, set your curfew hours (default **22:00 – 06:00**) and have someone else (like your partner) enter a **PIN**.

Loki lives in your macOS Menu Bar and starts automatically when you log in.

## How It Works

* **5 minutes before curfew:** You get a notification to save your work.
* **At curfew start:** Loki immediately triggers the macOS Lock Screen (`⌃⌘Q` style).
* **If you log back in during curfew:** A 20-second countdown prompt appears. Enter the PIN to unlock for the rest of the night, or the screen locks again.
* **Pause or Unlock:** Use **Pause Curfew** to pause for **15 min**, **30 min**, or **1 hour**, or **Unlock Tonight** to skip the rest of the night. You can re-engage early anytime with **Resume Curfew** or **Re-lock Tonight** (no PIN needed).
* **PIN-protected controls:** Changing the schedule, pausing, unlocking, changing the PIN, quitting, or uninstalling all require the PIN—even during the day.

## Forgot Your PIN?

Open **Settings...** from the Menu Bar and click **Start 24h Timer** under **Recovery**. After 24 hours, you can reset the PIN or uninstall Loki without the old PIN. (This does not bypass tonight's curfew, and can be cancelled anytime with the PIN.)

## Uninstall

Click the **Loki** icon in the Menu Bar → **Uninstall...** (or click the red **Uninstall** button in **Settings...**) and enter the PIN. Loki removes its config, unloads its login agent, and moves `Loki.app` to Trash.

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
