---
title: Deploy with MDM
description: Install and enroll Macs with Jamf Pro, Mosyle, Kandji, Fleet or Intune, without asking developers to do anything.
---

Your device management tool can install Spanley, connect each Mac to your server and start the background service. You need two things first:

1. Your server's HTTPS address.
2. An enrollment token, created in **Devices** by an admin. Give it an expiry date, and revoke it when the rollout is done.

MDM tools run as `root` and don't mark files as downloaded from the internet, so macOS doesn't ask for Apple notarization.

| | Script | Package |
| --- | --- | --- |
| **Works with** | Jamf Pro, Mosyle, Kandji, Fleet, Intune | Jamf Pro, Kandji, Fleet |
| **Installs for** | The logged-in user | The whole Mac |
| **Updates itself** | Yes | No, you deploy new versions |

Use the script unless your policy requires packages.

## Install with the script

Copy [macos-install-and-enroll.sh](https://github.com/karakanb/spanley/blob/main/deploy/mdm/macos-install-and-enroll.sh) into your MDM tool and run it as root. For the logged-in user, it:

1. Downloads the latest release from GitHub and checks it against the published checksums.
2. Installs it at `~/.local/bin/spanley`, owned by that user, so the daemon can [update itself](../clients/#automatic-updates).
3. Enrolls the Mac if it isn't enrolled yet.
4. Starts the background service.

You can run it again at any time to upgrade or repair an install. Macs that are already enrolled don't need the server address or token.

### Pass in your settings

**Jamf Pro** uses script parameters:

| Parameter | Value |
| --- | --- |
| `$4` | Server address, starting with `https://` |
| `$5` | Enrollment token |
| `$6` | Release version. Optional, defaults to the latest |
| `$7` | GitHub repository. Optional, defaults to `karakanb/spanley` |
| `$8` | `false` turns off automatic updates. Optional |

**Mosyle, Kandji, Fleet and Intune** use variables, set at the top of the script or in the tool: `SPANLEY_SERVER` and `SPANLEY_ENROLL_TOKEN`, plus the optional `SPANLEY_VERSION`, `SPANLEY_REPO` and `SPANLEY_AUTO_UPDATE=false`.

**To keep the token out of the script,** push a configuration profile based on [dev.spanley.agent.mobileconfig](https://github.com/karakanb/spanley/blob/main/deploy/mdm/dev.spanley.agent.mobileconfig) with `ServerURL` and `EnrollToken` filled in. The script reads both from the profile.

:::tip[Macs that are asleep or offline]
The script needs a logged-in user and a connection to your server. If nobody is logged in, it exits without changing anything. Run it at every login or on a schedule, not just once.
:::

## Install the package

1. Push a configuration profile based on [dev.spanley.agent.mobileconfig](https://github.com/karakanb/spanley/blob/main/deploy/mdm/dev.spanley.agent.mobileconfig) with `ServerURL` and `EnrollToken` filled in.
2. Deploy `spanley-X.Y.Z-macos-universal.pkg` from [GitHub Releases](https://github.com/karakanb/spanley/releases). It works on Apple silicon and Intel Macs.

The package installs to `/usr/local/bin/spanley`, enrolls the logged-in user with the profile's settings and starts the background service.

To enroll in a separate Jamf Pro policy instead, use [jamf-enroll.sh](https://github.com/karakanb/spanley/blob/main/deploy/mdm/jamf-enroll.sh) with the server address in `$4` and the token in `$5`.

## After the rollout

Macs enrolled this way have no owner, so their sessions show as **Unlinked**. [Assign each one to a member](../access/#device-owners).

Tell developers not to run `spanley login` on these Macs. It would replace the enrollment and create a second device record.
