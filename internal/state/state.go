package state

// State is the running process graph.
// Fields from src/rust/src/state.rs AppState are added when each pkg exists:
// config, database, beian, logs, proxy pool, ipv6 pool, task manager, batch tasks.
type State struct {
	ConfigPath  string
	ProjectRoot string
}

// BatchTask is one in-memory bulk query.
// Rust: src/rust/src/state.rs BatchTask.
type BatchTask struct {
	Name  string
	Total int
}
