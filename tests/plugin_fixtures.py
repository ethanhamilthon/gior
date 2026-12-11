"""Build module-level plugin declarations with access to test closures."""
from types import FunctionType, ModuleType

from giorlib.plugins.api import filepick, on, system_prompt


def plugin_module(*functions, events=None, prompt=None, files=None, name="fixture"):
    module = ModuleType(name)

    def add(fn, decorators):
        key = f"callback_{len(vars(module))}"
        clone = FunctionType(fn.__code__, fn.__globals__, key, fn.__defaults__, fn.__closure__)
        clone.__qualname__ = key
        clone.__module__ = name
        clone.__kwdefaults__ = fn.__kwdefaults__
        clone.__dict__.update(fn.__dict__)
        for decorator in decorators:
            decorator(clone)
        setattr(module, key, clone)

    for fn in functions:
        add(fn, ())
    for kind, fn in (events or {}).items():
        add(fn, (on(kind),))
    if prompt is not None:
        add(prompt, (system_prompt,))
    if files is not None:
        add(files, (filepick,))
    return module
