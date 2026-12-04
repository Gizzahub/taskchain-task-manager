# Contributor guidance

Use [SOUL.yaml](SOUL.yaml) for product design decisions.

This repository contains the public product, not private planning or live task data.
Use synthetic examples and tests. Keep private paths, credentials and boards out.

- Run `make check` before delivery.
- CLI stdout is the requested data only; diagnostics go to stderr.
- File reads must not execute commands embedded in task content.
- Preserve source bytes for no-op operations. Parsing a view is not serialization.
- Add tests for malformed input and boundary cases alongside implementation.
- Keep claim reservations separate from transitions; a done path is not proof of verified implementation.
- Preserve pending transition journals; never auto-delete locks or overwrite recovery conflicts.
