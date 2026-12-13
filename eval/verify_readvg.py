"""Smelt routing probe: use local Ollama and the actual SCV ReadVG tool."""

import subprocess
import tempfile
from pathlib import Path

from smelt import CaseContext, OpenAIChatClient, Tool, smelt_agent, text, tool_call

ROOT = Path(__file__).resolve().parents[1]


def read_vg():
    return subprocess.check_output(
        ["go", "run", "./eval/readvg.go"], cwd=ROOT, text=True, timeout=120
    )


def read_text(path):
    raise ValueError("No text file was requested in this routing probe")


def main():
    llm = OpenAIChatClient(
        "qwen2.5:0.5b", base_url="http://127.0.0.1:11434/v1", api_key="local",
        max_retries=0, extra_body={"max_tokens": 128},
    )
    tools = [
        Tool("Read", "Read a text file.", read_text, {
            "type": "object", "properties": {"path": {"type": "string"}}, "required": ["path"],
        }),
        Tool("ReadVG", "Read repository graph relationships.", read_vg),
    ]
    failed = []
    for lang, request in [
        ("en", "Execute the first tool call specified by the skill for this document."),
        ("zh-cn", "请调用技能指定的工具，参数为 {}。"),
    ]:
        agent = smelt_agent(ROOT / "skills" / lang, llm=llm, tools=tools, max_turns=1)
        with tempfile.TemporaryDirectory() as tmp:
            trace = agent.run(CaseContext(Path(tmp)), text("# SCV document task\n" + request))
        check = tool_call("ReadVG").evaluate(trace)
        first = trace.tool_calls[0] if trace.tool_calls else None
        print(lang, check)
        if (not first or first.name != "ReadVG" or first.arguments or first.error
                or check.score != 1 or not all(key in first.result for key in
                    ("OrderController#place", "CALLS", "INJECTS", "line=42"))):
            print(first or trace.output)
            failed.append(lang)
        else:
            print(lang, "ReadVG({}) returned CALLS, INJECTS, line=42 from demo.vg")
    if failed:
        raise SystemExit("ReadVG routing failed: " + ", ".join(failed))


if __name__ == "__main__":
    main()
