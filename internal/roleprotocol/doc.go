// Package roleprotocol is the pure codec and verification layer of file-role
// protocol v1 (specs/task-file-roles §14.1–§14.5): strict decoding, the E
// encoding and domain digests, selector/binding/history verification, support
// evidence and operator acknowledgement shapes, the source tuple and legacy
// transport, and the closed persistent role owner.
//
// The only consumer is the isolated, unexported Store publication unit.
// It has no live callers until publication and reader admission are separately
// accepted. The codec itself performs no I/O and reads no clock. Evidence
// digests alone cannot establish operational acceptance.
package roleprotocol
