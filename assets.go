// Package scv exposes the embedded SCV skill and command kit. The binary
// carries its own assets; woca's layered skill discovery is not used as a
// source of SCV content.
package scv

import "embed"

// SkillFS holds the SCV kit as shipped in this repository: skills/<lang>/
// SKILL.md, references/, templates/, examples/ and skills/scripts/.
//
//go:embed all:skills
var SkillFS embed.FS

// SkillRoot is the kit's prefix inside SkillFS.
const SkillRoot = "skills"
