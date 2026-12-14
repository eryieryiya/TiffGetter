"""TiffGetter-Web 的 Python sidecar 薄适配器。

把 TiffGetter-Contract 加入 sys.path 后启动其内部 sidecar 循环；
协议为 stdin/stdout JSON 行，供 TiffGetter-Go 执行器调用。
"""
import os
import sys

DEFAULT_CONTRACT_PATH = os.path.join('..', 'TiffGetter-Contract')


def contract_path() -> str:
    """返回 TiffGetter-Contract 的根目录。

    Returns:
        优先使用环境变量 TIFFGETTER_CONTRACT_PATH，否则使用项目同级目录。
    """
    return os.environ.get('TIFFGETTER_CONTRACT_PATH') or DEFAULT_CONTRACT_PATH


def main() -> None:
    """把契约项目加入模块搜索路径并运行 sidecar 服务。"""
    root = contract_path()
    if root not in sys.path:
        sys.path.insert(0, root)
    from tiffgetter.sidecar import serve

    serve()


if __name__ == '__main__':
    main()
