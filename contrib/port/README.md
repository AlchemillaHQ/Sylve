# FreeBSD port

`sysutils/sylve/` is the `sysutils/sylve` port from the FreeBSD ports tree, plus the changes the next release needs. It has the same layout as the ports tree, so it can be copied over a ports checkout as is.

## Not in the ports tree yet

- `files/sylve.in`: the shutdown hook. A shutdown from the shell (`shutdown -r now`, `reboot`, `poweroff`) runs `sylve host shutdown-guests`, which stops guests before the host goes down. `REQUIRE` gains `LOGIN jail libvirtd`, so Sylve stops before jails and libvirtd do. `sylve_shutdown_timeout` caps how long the stop may take. The subcommand is new after 0.3.1, so this goes in with the next version bump.

Clear this list once the port is updated.

## Keeping it in sync

`files/sylve.in` must match `internal/services/power/rcd/sylve`, with `%%PREFIX%%` as `/usr/local`, `%%ETCDIR%%` as `/usr/local/etc/sylve`, and without the installer's "Vendored by" note. `TestPortRCScriptMatchesEmbedded` fails when they differ. The installer's copy, `installer/backend/internal/assets/rcd/sylve`, is checked by `TestEmbeddedRCScriptMatchesInstaller`.

## Updating the port

1. Publish the release on GitHub with `sylve-web-assets.tar.gz`.

2. In `Makefile`, set `DISTVERSION` to the new version and remove `PORTREVISION`.

3. Copy the port over an up-to-date ports checkout, then regenerate `distinfo` and test the build:

   ```sh
   cp -R contrib/port/sysutils/sylve/ /usr/ports/sysutils/sylve/
   cd /usr/ports/sysutils/sylve
   make makesum
   make stage stage-qa check-plist
   ```

   `poudriere testport` gives a cleaner build check, in a fresh jail.

4. Check the change:

   ```sh
   git -C /usr/ports diff sysutils/sylve
   ```

   That diff is what goes to the ports tree. If it undoes something, the ports tree changed since the last sync (a `PORTREVISION` bump for a Go update, for example). Bring that change into `contrib/port` too.

5. From the Sylve checkout, copy the new `distinfo` back:

   ```sh
   cp /usr/ports/sysutils/sylve/distinfo contrib/port/sysutils/sylve/
   ```
