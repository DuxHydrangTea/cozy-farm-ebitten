# Native farm socket stopped witness

Pure client transport contingency. No gameplay shell or server behavior is
changed. The caller's existing account/mode/revision-floor checks remain
required; this helper is not a capability or a source of local coordinates.

`(*FarmSocket).StoppedWitness() (FarmPose, CadenceLease, bool)` is a single
mutex-protected observation. Success requires:

- 1.5s monotonic freshness of the last fully validated authoritative pose,
  live exact connection/generation, and server-reported `Moving=false`;
- current desired Stop **and** last successfully written direction Stop;
- no reserved write in flight, no pending differing direction, and
  pose's AckSeq exactly the last successfully written sequence.

False returns zero values. A local Stop call does not alter pose, ack or
server motion. A network ACK may arrive before Write returns; the read
decoder accepts the reserved in-flight sequence, but the witness stays
false until successful Write completion. Write failure retires the lease.
Callers recheck loaded/owned revision, confirmed mode and specialist state,
disable new input while starting an action, and compare the returned lease
identity. The private-house entry adapter uses this exact atomic witness.

The initial read, every later read, and each write are capped at the
monotonic frame freshness deadline. Only a newer validated pose renews it;
successful outgoing writes or duplicate server ticks do not. Stale pose,
lease and input fail closed, and the socket stops/closes rather than
continuing movement heartbeat. The writer coalesces at most 20 sends/s,
with a 500ms unchanged-direction keepalive and no queue. Direction sequence
cannot exceed the wire's signed-63-bit bound; server generation remains
exact full uint64. Done closes after both reader/writer workers terminate.

Tests use real loopback TCP/WebSocket for missing initial frames, stalled
pose while server continues reading input, pending Move/Stop and delayed
real ACK, generation above JS precision, and duplicate-tick rejection.
A deterministic unit witness separately exercises the in-flight marker.
No real farm save or public network used.
