import re
from dataclasses import dataclass
from pathlib import Path
ConfigurationError = ValueError

@dataclass(frozen=True)
class RenderingSettings:
    database_path: Path
    max_input_bytes: int = 200 * 1024 * 1024

    def __post_init__(self):
        if not isinstance(self.database_path, Path) or not self.database_path.is_absolute():
            raise ConfigurationError('Rendering 数据库必须使用已解析的绝对路径')
        if type(self.max_input_bytes) is not int or self.max_input_bytes < 1:
            raise ConfigurationError('Rendering 输入限制无效')

    @property
    def runtime_path(self):
        return self.database_path.parent.resolve()

    def account_path(self, owner):
        if not isinstance(owner, str) or not re.fullmatch('[A-Za-z0-9_-]{1,128}', owner):
            raise ValueError('invalid account id')
        root = self.runtime_path / 'accounts'
        path = (root / owner).resolve()
        if not path.is_relative_to(root):
            raise ValueError('account directory escaped owned storage')
        return path
