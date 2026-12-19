# fail2ban

Bans addresses that keep failing to sign in to Sylve, using PF.

Sylve has this built in: turn on Guard in System → Services, and it bans addresses that keep failing to sign in to Sylve or SSH without fail2ban. Use this setup if you'd rather run fail2ban yourself. The two don't conflict: Guard uses its own `sylve-guard` anchor.

Sylve logs each failed sign-in to `<dataPath>/logs.json` with the client address in `remote_ip`. The filter counts unknown users, wrong passwords and wrong two-factor codes. Lockouts, server errors and refusals after a correct password don't count.

## Setup

1. Install fail2ban:

   ```sh
   pkg install security/py-fail2ban
   ```

2. Copy the filter and the jail:

   ```sh
   cp filter.d/sylve.conf /usr/local/etc/fail2ban/filter.d/
   cp jail.d/sylve.local /usr/local/etc/fail2ban/jail.d/
   ```

3. In `jail.d/sylve.local`, set `logpath` to `<dataPath>/logs.json`, and `port` to the `port` and `httpPort` from `config.json`. A ban only blocks those ports.

4. Check the filter against your log, then start fail2ban:

   ```sh
   fail2ban-regex /var/db/sylve/logs.json /usr/local/etc/fail2ban/filter.d/sylve.conf
   sysrc fail2ban_enable=YES
   service fail2ban start
   ```

## Firewall

The `pf` ban action adds addresses to the `f2b-sylve` table in the `f2b/sylve` anchor. Sylve's firewall evaluates `anchor "f2b/*"` before its own rules, so bans apply while the Firewall service is enabled in Sylve. If you manage PF yourself, add `anchor "f2b/*"` to `pf.conf` before your pass rules.

```sh
fail2ban-client status sylve
pfctl -a f2b/sylve -t f2b-sylve -T show
```

## Reverse proxies

Behind a reverse proxy, requests come from the proxy's address. Add the proxy to `trustedProxies` in `config.json` (loopback is always trusted), and have it append the client address to `X-Forwarded-For`. Otherwise Sylve logs the proxy's address, and banning it locks everyone out.
