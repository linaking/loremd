# A web page is read by a built-in connector, approved per host

A `url` source pulls one web page as markdown, for docs with no git or markdown source. The request is loremd's own, never the agent's web tools, which can reword a page.

It's built in rather than a separate executable ([ADR 0001](0001-connectors-are-executables.md)) because only a built-in connector can ask for approval, and it needs one: a summary page can arrive in a teammate's push, so an unapproved fetch could read an internal address into the wiki.

A person approves each **host** (with its port, unless it's the scheme's own) once per wiki on each machine. That's looser than the exact-target rule of [ADR 0008](0008-command-and-file-sources-need-approval.md), and it's chosen so a new page on an approved host can be added and pulled without another prompt. The cost: a pushed page can make a teammate's machine request any page of a host they already approved. To keep the approval to that host:

- Nothing is requested before approval, the preview included, so the default title comes from the URL.
- Redirects can't leave the host or drop from `https` to `http`, and an advertised markdown version elsewhere is ignored.
- Only `http` and `https` URLs are accepted, without a user name, and with an ASCII host so a lookalike letter can't pose as another.

A markdown or plain text response is kept as is, as is an advertised markdown version (`<link rel="alternate" type="text/markdown">`). Otherwise only `<main>`, or else `<article>`, is converted, without its `<nav>`, so changes to the site's navigation don't make the source pending again. Conversion uses [html-to-markdown](https://github.com/JohannesKaufmann/html-to-markdown). Upgrading it can change its output, which makes a converted source pending again even though the page didn't change. A server that answers `304 Not Modified` puts that off until the page changes.

Pages behind a login are out of scope: a login page that answers with success would be saved as content. Those need a connector.
