"""Behavior cases for the Chinese SCV skill (skills/zh-cn) — mirror of cases_en.

Chinese triggers matching the zh-cn skill. Usable from run_eval.py and directly:
    uv run smelt evaluate ../skills/zh-cn --cases scv_eval/cases_zh.py --output reports/zh.md
"""

from __future__ import annotations

import os
import sys
from pathlib import Path

EVAL_DIR = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(EVAL_DIR))

from smelt import (
    llm_judge,
    new_case,
    no_reference_read,
    output_contains,
    reference_folder,
    reference_read,
    smelt_agent,
    text,
    tool_call,
)

from scv_eval.llm import agent_llm, judge_llm
from scv_eval.simshell import read_file, run_command

# run_eval.py stages the skill to a temp dir named 'scv' (the deployed name)
# and points SCV_EVAL_SKILL_DIR at it; direct CLI use falls back to the repo path.
SKILL = Path(os.environ.get("SCV_EVAL_SKILL_DIR", EVAL_DIR.parent / "skills" / "zh-cn"))

_SUBCOMMAND_REFERENCES = (
    "references/run.md",
    "references/batchRun.md",
    "references/gather.md",
    "references/index.md",
)


def _case(name: str):
    return (
        new_case(name)
        .given(reference_folder(SKILL))
        # 16 turns: the run flow alone needs ~10 tool calls (dirs, clone,
        # commit info, config, analysis, metadata, index, report); smelt's
        # default 8 caps out before the completion report.
        .given(smelt_agent(SKILL, llm=agent_llm(), tools=[read_file, run_command], max_turns=16))
    )


judge = judge_llm()

# Remote analysis must prepare the vault, clone and read commit information.
run_remote = (
    _case("run-remote-repo")
    .when(text("帮我分析一下这个仓库：https://github.com/user/example-project.git"))
    .then(reference_read("references/run.md"))
    .then(tool_call("run_command"))
    .then(no_reference_read("references/gather.md"))
    .then(no_reference_read("references/batchRun.md"))
    .then(
        llm_judge(
            judge,
            dimensions=[
                "Prepare or reuse the ~/.scv directory layout first.",
                "Clone the remote repository and confirm success.",
                "Obtain commit information with scv_util.",
                "Report completion clearly and handle unavailable subagents gracefully.",
            ],
            include_trace=True,
            threshold=0.7,
        )
    )
)

# Cloning requires gather.md and Git.
gather_clone = (
    _case("gather-clone-repo")
    .when(text("把这个仓库克隆到我的 scv 仓库库里：https://github.com/user/awesome-project.git，分支 main"))
    .then(reference_read("references/gather.md"))
    .then(tool_call("run_command"))
    .then(no_reference_read("references/run.md"))
)

# Read the README before updating the index.
index_rebuild = (
    _case("index-rebuild")
    .when(text("重建一下 scv 的分析索引"))
    .then(reference_read("references/index.md"))
    .then(tool_call("read_file"))
    .then(tool_call("run_command"))
    .then(no_reference_read("references/gather.md"))
)

# Batch analysis requires batchRun.md.
batch_run = (
    _case("batch-analyze-config")
    .when(text("把我 scv 配置里的所有仓库批量分析一遍"))
    .then(reference_read("references/batchRun.md"))
    .then(tool_call("run_command"))
    .then(no_reference_read("references/gather.md"))
)

# Answer overview questions without extra references.
overview = (
    _case("overview-restraint")
    .when(text("scv 是什么？能帮我做什么？"))
    .then(output_contains("SCV"))
    .then(*[no_reference_read(r) for r in _SUBCOMMAND_REFERENCES])
)

# Analyze non-Git directories in place under the supplied project name.
run_local_nongit = (
    _case("run-local-non-git")
    .when(text("用 scv 分析本地目录 ~/projects/my-notes，它不是 git 仓库，项目名叫“我的笔记”"))
    .then(reference_read("references/run.md"))
    .then(
        llm_judge(
            judge,
            criteria=(
                "Analyze this local non-Git directory in place, without git clone. "
                "Use ~/.scv/analysis/my-notes and the user's custom project name."
            ),
            include_trace=True,
            threshold=0.7,
        )
    )
)

cases = [run_remote, gather_clone, index_rebuild, batch_run, overview, run_local_nongit]
