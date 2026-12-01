#!/usr/bin/env python3
"""Load the shared CLI checks for use by cases covering new behavior."""
import importlib.util
from pathlib import Path

# Shared helpers for new CLI cases.
# - spec locates the permanent CLI checks beside this script.
# - baseline exposes those checks and their test helpers.
spec = importlib.util.spec_from_file_location('baseline', Path(__file__).with_name('cli-checks.py'))
baseline = importlib.util.module_from_spec(spec)
spec.loader.exec_module(baseline)


# No open change. Add permanent or inverse cases here before implementation.

if __name__ == '__main__':
    print('No open behavior change.')
