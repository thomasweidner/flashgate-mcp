package execution

// BindCatalogFixtureSession exposes the trusted constructor only to tests.
var BindCatalogFixtureSession = newSession

// NewCatalogFixtureRecorder supplies the same in-memory audit sink to the
// public catalog tests. Its read callback closes and drains the recorder.
var NewCatalogFixtureRecorder = newCatalogFixtureRecorder
