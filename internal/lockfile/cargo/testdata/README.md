# Cargo fixtures

- `workspace`: written for these tests. Only path crates, so `cargo tree --offline` can check it.
- `ripgrep`: `Cargo.lock` and the manifests of [ripgrep](https://github.com/BurntSushi/ripgrep) at tag `14.1.1`, unchanged, under its [MIT license](ripgrep/LICENSE-MIT).

With `cargo` installed, `DEPLENS_CARGO_TEST=1 go test ./internal/lockfile/cargo` compares what deplens reads with `cargo tree`.
