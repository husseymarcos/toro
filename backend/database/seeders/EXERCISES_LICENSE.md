# Exercise dataset license and provenance

`exercises.json` in this directory is seeded into the `exercises` table by
the `exercises` seeder (see `exercises.go` in this directory).

- Source: [free-exercise-db](https://github.com/yuhonas/free-exercise-db)
- Upstream file: `dist/exercises.json` at commit
  `1932bd844ae839ec2d9bcdc95be43f49636ee0d4`
- Retrieved: 2026-12-09
- Projection: upstream entries reduced to the fields the seeder consumes
  (`id`, `name`, `equipment`, `primaryMuscles`, `secondaryMuscles`,
  `instructions`). Image paths are dropped; exercise images are out of
  scope for this seed (issue #20). Text content is otherwise unmodified:
  normalization (muscle casing, equipment vocabulary, cue-note joining)
  happens in the seeder, not in this file.
- License: The Unlicense (public domain). Full text below, as published
  upstream in `LICENSE.md`.

## The Unlicense

This is free and unencumbered software released into the public domain.

Anyone is free to copy, modify, publish, use, compile, sell, or
distribute this software, either in source code form or as a compiled
binary, for any purpose, commercial or non-commercial, and by any
means.

In jurisdictions that recognize copyright laws, the author or authors
of this software dedicate any and all copyright interest in the
software to the public domain. We make this dedication for the benefit
of the public at large and to the detriment of our heirs and
successors. We intend this dedication to be an overt act of
relinquishment in perpetuity of all present and future rights to this
software under copyright law.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,
EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
IN NO EVENT SHALL THE AUTHORS BE LIABLE FOR ANY CLAIM, DAMAGES OR
OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE,
ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR
OTHER DEALINGS IN THE SOFTWARE.

For more information, please refer to <https://unlicense.org>
