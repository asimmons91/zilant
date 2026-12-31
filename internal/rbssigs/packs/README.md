# Embedded RBS signature packs

Generated canonical signature packs live under `packs/<engine-profile-id>/`.
Each pack directory contains a strict JSON `manifest.json` and canonical UTF-8/LF
`.rbs` source files. Committed data is generated/checked offline by
`zilant-tool rbs-packs` and `zilant-tool rbs-profile`.
