# Code and data from other projects

These parts keep their own licences. The rest of the repository is under
[LICENSE](LICENSE).

| Where | From | Licence |
| --- | --- | --- |
| `shortest`, `round_to_odd` and `log2_pow10` in `lang/runtime/num.c` | [Drachennest](https://github.com/abolz/Drachennest), copyright 2020 Alexander Bolz, changed | Boost 1.0: [text](lang/runtime/LICENSE-BOOST.txt). Compiled programs need no notice. |
| `bench/holdout-v2/markdown/testdata/corpus.md` | documents of goldmark v1.8.8, zap v1.28.0, miekg/dns v1.1.74 and protobuf-go v1.36.12, joined | MIT (goldmark, zap) and BSD 3-clause (dns, protobuf-go): the `LICENSE.*` files beside it |
| `bench/holdout-v2/protobuf/testdata/descriptors.bin` | descriptors of the schemas in protobuf-go v1.36.12 | BSD 3-clause: [text](bench/holdout-v2/markdown/testdata/LICENSE.protobuf@v1.36.12) |

Go modules named in the `go.mod` files are downloaded, not copied here, and have
licences of their own.
