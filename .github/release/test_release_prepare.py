#!/usr/bin/env python3
"""Stdlib tests for release_prepare commit notes and body selection."""

from __future__ import annotations

import unittest

import release_prepare as rp


class CommitNotesTests(unittest.TestCase):
    """commit_notes grouping and exclusions."""

    def test_groups_feat_fix_refactor(self) -> None:
        """feat/fix/refactor land under Added/Fixed/Changed with scope kept."""
        notes = rp.commit_notes(
            [
                ("feat(users): invite from /users (#21)", ""),
                ("fix(reviews): drop Message column", ""),
                ("refactor(store): unify entity state", ""),
                ("chore(ci): ignore me", ""),
                ("docs: also ignore", ""),
            ]
        )
        self.assertIn("### Added", notes)
        self.assertIn("- users: invite from /users (#21)", notes)
        self.assertIn("### Fixed", notes)
        self.assertIn("- reviews: drop Message column", notes)
        self.assertIn("### Changed", notes)
        self.assertIn("- store: unify entity state", notes)
        self.assertNotIn("ignore me", notes)
        self.assertNotIn("also ignore", notes)

    def test_non_conventional_goes_to_changed(self) -> None:
        """Bare subjects without a type prefix go under Changed."""
        notes = rp.commit_notes([("Add UI to trigger screenshots", "")])
        self.assertIn("### Changed", notes)
        self.assertIn("- Add UI to trigger screenshots", notes)

    def test_empty_when_only_excluded(self) -> None:
        """Only chore/ci/docs/test/style/build yields an empty string."""
        notes = rp.commit_notes(
            [
                ("chore: bump deps", ""),
                ("ci: tweak workflow", ""),
                ("test: add coverage", ""),
            ]
        )
        self.assertEqual(notes, "")


class BumpKindTests(unittest.TestCase):
    """SemVer bump from Conventional Commits."""

    def test_fix_only_is_patch(self) -> None:
        """A fix-only set of commits must bump patch, not minor."""
        self.assertEqual(
            rp.bump_kind([("fix(users): let realm owners invite", "")]),
            "patch",
        )

    def test_feat_is_minor(self) -> None:
        """A feat commit bumps minor."""
        self.assertEqual(
            rp.bump_kind([("feat(ui): add table", ""), ("fix: typo", "")]),
            "minor",
        )

    def test_breaking_is_major(self) -> None:
        """A breaking marker bumps major."""
        self.assertEqual(
            rp.bump_kind([("feat!: redesign api", "")]),
            "major",
        )


class ChooseBodyTests(unittest.TestCase):
    """Body selection: curated > generated > refresh/skip."""

    def test_curated_wins(self) -> None:
        """Curated [Unreleased] bullets are used as-is."""
        curated = "### Added\n\n- hand-written note\n"
        body, bump, _ = rp.choose_body(
            curated,
            [("feat(x): ignored because curated", "")],
            "refresh",
        )
        self.assertEqual(body, curated)
        self.assertEqual(bump, "minor")

    def test_generated_when_unreleased_empty(self) -> None:
        """Empty [Unreleased] with feat/fix commits yields generated notes."""
        body, bump, _ = rp.choose_body(
            "",
            [("fix(users): invite from /users", "")],
            "refresh",
        )
        assert body is not None
        self.assertIn("### Fixed", body)
        self.assertIn("- users: invite from /users", body)
        self.assertEqual(bump, "patch")

    def test_refresh_when_nothing_user_facing(self) -> None:
        """on_empty=refresh with only chore commits uses dependency-refresh body."""
        body, bump, force = rp.choose_body(
            "",
            [("chore: lockfile", "")],
            "refresh",
        )
        self.assertEqual(body, rp.DEPENDENCY_REFRESH_BODY)
        self.assertEqual(bump, "minor")
        self.assertTrue(force)

    def test_skip_when_nothing_user_facing(self) -> None:
        """on_empty=skip with only chore commits skips the release."""
        body, bump, _ = rp.choose_body(
            "",
            [("chore: lockfile", "")],
            "skip",
        )
        self.assertIsNone(body)
        self.assertEqual(bump, "patch")


class HeadingStyleTests(unittest.TestCase):
    """[vX.Y.Z] vs [X.Y.Z] detection."""

    def test_detects_v_prefix(self) -> None:
        """Python-service changelogs keep the leading v in headings."""
        text = "## [Unreleased]\n\n## [v2.57.0] - 2026-09-27\n"
        self.assertEqual(rp.detect_link_prefix(text, ["pyproject.toml"]), "v")

    def test_detects_no_prefix(self) -> None:
        """Portal/frontend changelogs omit the leading v."""
        text = "## [Unreleased]\n\n## [2.83.0] - 2026-09-27\n"
        self.assertEqual(rp.detect_link_prefix(text, ["package.json"]), "")

    def test_defaults_from_version_files(self) -> None:
        """With no prior headings, pyproject.toml implies a v prefix."""
        text = "## [Unreleased]\n\n"
        self.assertEqual(rp.detect_link_prefix(text, ["pyproject.toml"]), "v")
        self.assertEqual(rp.detect_link_prefix(text, ["package.json"]), "")


if __name__ == "__main__":
    unittest.main()
