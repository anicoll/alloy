## Enabled strategies

| Family | Generated | Distinct | Compiled | Transformed | Own strategy rewritten | Feature storage rewritten | Retained storage rewritten | Declined | No site | Harness errors | Output differences | Timeouts | Rewritten programs (sites) by strategy |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| bytes | 1500 | 1491 | 1500 | 757 (50%) | 757 | - | 167 | 743 | 0 | 0 | 0 | 0 | buffer 757 (979) |
| typed | 1500 | 1420 | 1500 | 1311 (87%) | 1311 | - | 157 | 189 | 0 | 0 | 0 | 0 | typed_record 1311 (2293) |
| typedslices | 1500 | 1343 | 1500 | 797 (53%) | 797 | - | 124 | 703 | 0 | 0 | 0 | 0 | typed_slice 797 (838) |
| growth | 1500 | 1457 | 1500 | 1102 (73%) | 1102 | - | 0 | 398 | 0 | 0 | 0 | 0 | growth 1102 (1523) |
| regions | 1500 | 1461 | 1500 | 1216 (81%) | 842 | - | 14 | 284 | 0 | 0 | 0 | 0 | buffer 376 (614), region 842 (2280) |
| generics | 1500 | 1474 | 1500 | 978 (65%) | 978 | 451 | 0 | 522 | 0 | 0 | 0 | 0 | buffer 978 (1429), typed_record 978 (978) |
| methodvalues | 1500 | 1478 | 1500 | 433 (29%) | 433 | 0 | 0 | 1067 | 0 | 0 | 0 | 0 | buffer 433 (433) |
| reflection | 1500 | 1485 | 1500 | 433 (29%) | 433 | 0 | 0 | 1067 | 0 | 0 | 0 | 0 | buffer 433 (433) |
| combined | 1500 | 1500 | 1500 | 1331 (89%) | 1331 | - | 101 | 169 | 0 | 0 | 0 | 0 | buffer 635 (1441), growth 1110 (1110), region 817 (2324), typed_record 1296 (2516), typed_slice 1189 (1199) |
| **total, enabled strategies** | 13500 | 13109 | 13500 | 8358 (62%) | 7984 | 451 | 563 | 5142 | 0 | 0 | 0 | 0 | buffer 3612 (5329), growth 2212 (2633), region 1659 (4604), typed_record 3585 (5787), typed_slice 1986 (2037) |

Notes:

- methodvalues: no program rewrote the storage its feature acts on; the rewrites are beside the feature
- reflection: no program rewrote the storage its feature acts on; the rewrites are beside the feature

Problems: none.

## Slot reuse: switched off by default, verification only

No programs.

## Problems of the rows and files

None.
