## Environment and binaries before tests

- Before running `go test` or a build, check `env | grep -E 'GT_DOLT_PORT|BD_'` first. A suite
  that can reach a live Dolt server through an inherited port setting is how a database gets
  migrated by accident; unset or override those variables for the test, never after it.
- Never point a `bd` you built from this tree at the town database. A locally built `bd` can carry
  a newer schema than the installed one and migrates the town database past it. Use the installed
  `bd` for town work, and use a temporary database directory for anything you build.
