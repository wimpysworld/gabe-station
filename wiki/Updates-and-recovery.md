# Updates and recovery

> [!NOTE]
> There is no public update feed. Ordinary builds have updates turned off. Developers have tested signed updates in a virtual machine with a private feed.

The console keeps two releases. An update goes beside the running release, so you can play while it downloads. Games, saves and settings belong to neither release, and an update does not change them.

## Install an update

In the Control Centre, move to **Updates** with the D-pad. You can read the installed release notes offline. Choose **Check for updates** to compare them with the notes for a newer release. **Release notes unavailable** means the console has no verified notes for that release. It does not mean the update failed.

**Stage update** installs the release without restarting. You can still read both sets of notes. To start the new release, choose **Restart console** and confirm.

You can also use the system settings of Steam, or [`gabectl`](Control-with-gabectl). The console never restarts by itself after an update. The new release starts at the next restart.

`gabectl status` shows the last result:

| Result | Meaning |
| --- | --- |
| `offline` | The feed did not answer |
| `refused` | The feed has no valid signature from a trusted key, or cannot be read |
| `current <version>` | There is nothing newer |
| `available <version>` | A newer release exists |
| `downloading <version>` | The release is on its way to the disk |
| `staged <version>` | The release starts at the next restart |
| `rejected <version>` | The newest release failed three starts, or you went back to the previous one. Only a newer release replaces it |
| `unconfirmed <version>` | The running release is still on trial, so nothing was installed. Try again later |
| `failed <version>` | The release was not installed. Try again |

Steam cannot show all of these. It also shows that the console is up to date when the check itself failed, for example without a network.

## A new release is on trial

A new release has three attempts to start. The console confirms it when the system, the storage, the graphics and Steam have all worked for 30 seconds.

If the release is not confirmed within three minutes, the console restarts by itself. After the third failure, it starts the previous release.

Hardware profiles and hardware tests are available from the first start after the confirmation.

## The screen stays black or frozen

Nothing restarts a console that hangs completely.

1. Wait five minutes, so that the checks have time to finish.
2. Hold the power button until the console turns off.
3. Turn it on again.

Each such start uses one attempt. The fourth start is therefore the previous release.

## Go back to the previous release

When the console works, run `gabectl rollback`, and then restart it. This needs no network. The console does not install the rejected release again, but you can still choose it in the start menu.

When it does not work, choose a release in the start menu:

1. Connect a keyboard.
2. Hold the space bar while the console starts.
3. Choose a release. Each release has a second entry with `(Safe)` in its name, which starts without experimental hardware settings.

If neither release starts, [repair the disk](Install-and-repair#install-or-repair).
