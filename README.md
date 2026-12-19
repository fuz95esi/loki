<h1><img src="resources/icon.png" alt="Loki" width="80" align="absmiddle" />&nbsp; Loki</h1>

A lightweight macOS Menu Bar curfew app, built as an alternative to Apple's Screen Time app—which I found caused horrible prolonged CPU spikes when unlocking. At your scheduled bedtime, Loki simply triggers the macOS Lock Screen and keeps it locked until morning, without sleeping your Mac.

## Install

1. Copy `Loki.app` into `/Applications`.
2. Open **Loki** from Applications.
3. On first launch, set your curfew hours (default **22:00 – 06:00**) and have someone you trust enter a **PIN**.

Loki lives in your macOS Menu Bar and starts automatically when you log in.

## How It Works

* **5 minutes before curfew:** You get a notification to save your work.
* **At curfew start:** Loki immediately triggers the macOS Lock Screen (`⌃⌘Q` style).
* **If you log back in during curfew:** A 20-second countdown prompt appears. Choose a timed pause (**15 min**, **30 min**, **1 hour**) or **Skip Curfew** and enter the PIN (or an **OTP Code** if enabled), or the screen locks again.
* **Pause or Skip:** Use **Pause Curfew** to pause for **15 min**, **30 min**, or **1 hour**, or **Skip Curfew** to skip the rest of the night. You can re-engage early anytime with **Resume Curfew** or **Re-lock Tonight** (no PIN needed).
* **PIN-protected controls:** Changing the schedule, editing permanent settings, changing the PIN, quitting, or uninstalling all require the PIN—even during the day.

## OTP Code (Optional)

In **Settings... → Curfew → OTP Code**, click **Set Up** and enter your PIN to link an authenticator app or password manager by scanning the QR code (or copying the setup key):

* **Temporary overrides only:** 6-digit OTP codes work for **Pause Curfew**, **Skip Curfew**, **Pause Site Blocking**, and the **Curfew Active** prompt—so someone you trust can send you a short-lived code without sharing the permanent PIN.
* **Single-use per window:** Each OTP code can only be used once, and permanent changes (editing the schedule, unblocking sites, disabling Website Blocking, changing the PIN, removing OTP Code, quitting, or uninstalling) still require the **PIN**.

## Website Blocking (Optional)

In **Settings... → Websites**, you can block distracting sites system-wide via `/etc/hosts`:

* **One-time setup:** Click **Enable** and approve the macOS admin prompt once to install Loki's small system helper (`com.loki.blocker`).
* **Curated presets & custom domains:** Toggle popular sites on or add your own domains without a PIN.
* **PIN-protected unblocking:** Turning a site off, removing a domain, pausing site blocking (**15 min**, **30 min**, or **1 hour**), or clicking **Disable** (which removes the system helper) requires the PIN. You can re-block early anytime with **Resume Now** or **Resume Site Blocking** in the Menu Bar (no PIN needed).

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

If you enabled **Website Blocking**, also remove the system helper and any `# BEGIN LOKI BLOCK` section in `/etc/hosts`:

```bash
sudo launchctl bootout system/com.loki.blocker
sudo /Library/PrivilegedHelperTools/com.loki.blocker --clean-hosts
sudo rm -f /Library/LaunchDaemons/com.loki.blocker.plist /Library/PrivilegedHelperTools/com.loki.blocker
```

Then drag `Loki.app` from `/Applications` to the Trash.

</details>
