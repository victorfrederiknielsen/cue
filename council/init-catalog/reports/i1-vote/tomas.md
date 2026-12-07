The vote is for Lena. Her design is the best base to build on. Its keys all pass the chair's check, and its guard limit on `gh issue comment` is the strongest of the five (Ada says so too). It has the fullest catalogue, and its layout (header, grid, list, detail block) is the one the council leans to. It has already conceded the type record and the unchecked state. What remains is small: fold `ticket-sync` into `pr-link`, swap the write for a fixed-label integer write, and take Mara's `.cue/facts.json`, Kenji's `needs` rule, and Ada's hold on the write grant.

Mara has the best screens, but a stronger base needs an owner who also covers coverage and safety. Kenji's write and rules are the narrowest, but his list layout fails on mono.

My own design scores lowest on keys. It uses `n`, `c`, and `r`, which are already bound, and it has `check-run`, which runs tests.

```json
{"vote": "lena", "scores": {"tomas": {"coverage": 7, "upstream": 6, "ux": 5, "safety": 6, "cost": 7}, "lena": {"coverage": 8, "upstream": 8, "ux": 7, "safety": 7, "cost": 6}, "mara": {"coverage": 7, "upstream": 7, "ux": 9, "safety": 7, "cost": 6}, "kenji": {"coverage": 8, "upstream": 7, "ux": 5, "safety": 8, "cost": 7}, "ada": {"coverage": 5, "upstream": 6, "ux": 4, "safety": 8, "cost": 5}}}
```
