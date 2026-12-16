# bink2dec: libbink2 Bink 2 picture decoder (FORK.md 100)

The `.c` and `.h` files in this folder are the decoder part of
[libbink2](https://github.com/raynorpat/libbink2), commit
`dc30c1cdbd40ee6c9b19806d10c5c4899ec53576`, copied **unmodified**
(the encoder, tools, tests and players are left out). libbink2 is licensed
under the GNU Lesser General Public License, version 2.1 or later; its
licence text is in `LICENSE` here. Its own credits are in the upstream
`CONTRIBUTORS.md` (based on the FFmpeg Bink 2 work of Konstantin Shishkov and
Paul B Mahol).

`decoder.go` is fork code (GPL-3.0-or-later) that wraps the library with cgo
and sets `bink.OpenBink2`, so the Filediver GUI preview and the MP4 export can
show Bink 2 pictures. To swap in a different libbink2 version, replace the
C files with the upstream ones of that version and rebuild.

Known limit: HD2 8.0.x videos are `KB2n`, a revision libbink2 decodes
without its post-reconstruction filters (see upstream `docs/bink2.md`).
Pictures are right on keyframes; on some videos dark blocks build up on the
frames between keyframes.
