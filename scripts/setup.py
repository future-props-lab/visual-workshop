"""Install this workshop and its pinned Core; opt into a local Core with --core-source."""

import argparse
import runpy
from pathlib import Path

from core_dependency import prepare_core, setup_lock


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--core-source", type=Path, help="Local fpl-core repository (for example ../fpl-core)")
    parser.add_argument("--desktop", action="store_true", help="Also install the desktop launcher and Electron")
    options = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    with setup_lock(root):
        core = prepare_core(root, options.core_source)
        installer = runpy.run_path(str(core / "packages/js/runtime/workshop-build/install.py"))
        installer["install_workshop"](root, desktop=options.desktop)


if __name__ == "__main__":
    main()
