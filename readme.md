# noc

A live wallboard of the web traffic of a network. It reads the access logs of Traefik from Loki. Every request is a ball
that flies in, and its answer flies out again.

- **internet**: a map with the visitors of the machine that faces the internet.
- **lan**: who asks which service inside the network.

This scratches my own itch. It is made for my network and my taste, and I have no plans to make it easy to host or to
rebrand for others. The code is open to read and to borrow from, but do not expect support, or settings for another setup.

A public copy with made-up traffic runs at [noc.simoncor.net](https://noc.simoncor.net). Development happens at
[git.simoncor.net/golang/noc](https://git.simoncor.net/golang/noc). The
[repository on GitHub](https://github.com/scornet256/noc) is a mirror of it.

It is for looking at, not for bookkeeping. It keeps the last 24 hours in memory, reads them from Loki again after a
restart, and goes on from now when it missed something.

## Try it

```sh
go run . demo
```

Then open <http://localhost:8080>. The traffic is made up, and it connects to nothing.

## Run it

```sh
NOC_LOKI=http://loki.example.com:3100 go run .
```

There is no login, so keep it inside your network: it shows addresses and paths.

At most 100 pages can be open, and 10 for one address. Behind a proxy that is the address the proxy puts last in
`X-Forwarded-For`, which only counts when the proxy is on this machine or in a private network.

| Variable       | Default                 | What                                                                      |
| -------------- | ----------------------- | ------------------------------------------------------------------------- |
| `NOC_LISTEN`   | `:8080`                 | Address to listen on                                                      |
| `NOC_NAME`     | `noc`                   | Title of the page                                                         |
| `NOC_LOKI`     | `http://localhost:3100` | Address of Loki                                                           |
| `NOC_APP`      | `traefik-access`        | The `app` label of the access logs                                        |
| `NOC_EDGE`     | `vps`                   | The `instance` label, up to the first dot, of the machine on the internet |
| `NOC_HUB`      | `52.4,4.9`              | Where that machine is on the map                                          |
| `NOC_HUB_NAME` | `vps in Holland`        | What the map calls it                                                     |
| `NOC_ROUTER`   |                         | Address that hides everyone outside the server network                    |
| `NOC_OUTSIDE`  | `trusted`               | What to call those, when they did not come through the edge               |
| `NOC_IGNORE`   |                         | Addresses or networks of monitoring, with commas                          |
| `NOC_HIDE`     |                         | Services to leave out, with commas                                        |
| `NOC_NAMES`    |                         | Names, such as `192.0.2.1=home,2001:db8::/32=crawler`                     |
| `NOC_GEO`      |                         | Database for the map, see below                                           |
| `NOC_OWNERS`   |                         | Database for the owners of addresses, see below                           |
| `NOC_METRICS`  |                         | VictoriaMetrics or Prometheus with `probe_success`, see below             |
| `NOC_DNS`      | that of the system      | DNS server for the names of machines, such as `192.0.2.53:53`             |

The map needs [DB-IP City Lite](https://db-ip.com/db/download/ip-to-city-lite) as an `.mmdb` file, and
the owners [DB-IP ASN Lite](https://db-ip.com/db/download/ip-to-asn-lite). Both come out every month. Addresses are
looked up on the machine itself, and never sent anywhere.

Checks count for the service named after the first part of the address. One with `location="external"` goes before the
others; those are for services that refuse everyone from outside.

## Good to know

- Traefik has to log in its common format, with syslog or Alloy setting the labels `app` and `instance`.
- Queries in a path are never shown, and of a path that worked only the start.

## Test

```sh
go test ./...
node --test internal/web/testjs/*.test.js
```

## Thanks

This wallboard stands on the work of others:

- [simon/design](https://git.simoncor.net/simon/design): the look, with `style.css`, `palettes.css` and `palette.js`
  copied from it (MIT)
- [Natural Earth](https://www.naturalearthdata.com): the borders of countries on the map (public domain)
- [DB-IP](https://db-ip.com): where addresses are and who they belong to (CC BY 4.0); not in this repository
- [maxminddb-golang](https://github.com/oschwald/maxminddb-golang): reads those databases (ISC)
- [Maven Pro](https://fonts.google.com/specimen/Maven+Pro) and
  [JetBrains Mono](https://www.jetbrains.com/lp/mono/): the letters (OFL, in
  [`OFL.txt`](internal/web/static/fonts/OFL.txt))
- [Catppuccin](https://catppuccin.com), [Gruvbox](https://github.com/morhetz/gruvbox),
  [Nord](https://www.nordtheme.com), [Rosé Pine](https://rosepinetheme.com),
  [Tokyo Night](https://github.com/folke/tokyonight.nvim) and
  [Noctalia](https://github.com/noctalia-dev/noctalia-shell): the colours of the palettes

## Licence

Copyright © 2026 Simon Cornet, under the [MIT licence](LICENSE): use it, change it and share it, also in something you
sell, as long as the notice in that file stays with it. It comes without support or warranty.

The licence is for the code. The letters and the databases have the licences of their own makers.
