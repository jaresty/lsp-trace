# V3 caller callbacks

`../scripts/caller_agent.py` is a host-neutral callback library, not a command launcher. `select_mode` and `bind_actors` bind the host's observed capabilities and identities. Same-thread sequential review is not an independent reviewer. The selected mode is sealed before acquisition.

`Service.run` uses caller-supplied wait, verified-bundle read, author, submit, and terminal verification callbacks. Preserve exact response bytes and role order. A callback return is not a custody proof or acceptance; use the actual verifier result. A service with an uncertain effect must not retry or resume. The library does not acquire input, launch agents or providers, or implement the public census CLI.
