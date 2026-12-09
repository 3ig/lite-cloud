# Security policy

lite-cloud holds people's private files, so security reports are very welcome.

## Reporting a vulnerability

Please **don't open a public issue**. Report it privately through GitHub:
*Security* tab → *Report a vulnerability*
(<https://github.com/3ig/lite-cloud/security/advisories/new>).

Include what you found, how to reproduce it, and the version (`lite-cloud version`).
You'll get a reply within a week. Once a fix is released, the advisory is published
with credit to you, unless you'd rather stay anonymous.

## Supported versions

Only the latest release gets security fixes.

## Scope

Of particular interest:

- reaching files outside `data_root`, or outside a shared folder through a share link
- authentication or session bypass, CSRF, XSS in the web UI or share pages
- guessing share link tokens or app tokens, or getting around the login rate limit

Out of scope: problems that need an already compromised server or a malicious
administrator, and missing hardening in a reverse proxy you configured yourself.
