#!/usr/bin/env python3
"""Create one new PalDefender token on the game host.

This optional tool only creates a file in an existing RESTAPI/Tokens directory.
It has no network client and never prints credentials or reloads the server.
"""

import argparse
import json
import os
from pathlib import Path
import re
import secrets
import sys
import tempfile


GROUPS = {
    "read": [
        "REST.Version.Read",
        "REST.Players.Read",
        "REST.Player.Read",
        "REST.Pals.Read",
        "REST.Items.Read",
        "REST.Techs.Read",
        "REST.Progression.Read",
        "REST.Guilds.Read",
        "REST.Guild.Read",
        "REST.Banlist.Read",
    ],
    "items": ["REST.Items.Give"],
    "mod": [
        "REST.Summon.Pal",
        "REST.Summon.NPC",
        "REST.Techs.Learn",
        "REST.Techs.Forget",
        "REST.Base.Delete",
        "REST.Punishments.Ban",
        "REST.Punishments.Unban",
        "REST.Punishments.BanIP",
        "REST.Punishments.UnbanIP",
        "REST.Punishments.Kick",
        "REST.Messages.Send.PlayerChat",
        "REST.Messages.Send.GlobalChat",
        "REST.Messages.Send.GuildChat",
        "REST.Messages.Send.Log.Normal",
        "REST.Messages.Send.Log.Important",
        "REST.Messages.Send.Log.VeryImportant",
        "REST.Messages.Broadcast",
        "REST.Messages.Alert",
        "REST.Reload.Config",
    ],
    "grant": [
        "REST.Items.Give",
        "REST.Pals.Give",
        "REST.PalTemplates.Give",
        "REST.PalEggs.Give",
        "REST.Progression.Give",
    ],
}
NAMES = {"read": "PalConsole-Read", "items": "PalConsole-Items", "grant": "PalConsole-Grant", "mod": "PalConsole-Operations"}


def create(directory, name, permissions):
    # Preserve the final symlink for the explicit safety check below.
    directory = Path(directory).absolute()
    if directory.is_symlink() or directory.name != "Tokens" or directory.parent.name != "RESTAPI":
        raise ValueError("请指定游戏侧现有 RESTAPI/Tokens 目录，末级目录不能是符号链接")
    if not directory.is_dir() or directory.resolve().parts[-2:] != ("RESTAPI", "Tokens"):
        raise ValueError("请先确认游戏已加载 PalDefender，并生成 RESTAPI/Tokens 目录")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_-]{0,63}", name) or name.lower() == "tokenexample":
        raise ValueError("令牌名称不合法，不能包含路径、扩展名或使用 TokenExample")
    destination = directory / (name + ".json")
    if any(p.name.casefold() == destination.name.casefold() for p in directory.iterdir()):
        raise FileExistsError()
    contents = {"Name": name, "Token": secrets.token_hex(32), "Permissions": permissions}
    owner = directory.stat()
    fd, temporary = tempfile.mkstemp(dir=directory, prefix=".new-pd-", suffix=".tmp")
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            os.fchmod(f.fileno(), 0o600)
            json.dump(contents, f, ensure_ascii=False, indent=2)
            f.write("\n")
            f.flush()
            if os.geteuid() == 0:
                os.fchown(f.fileno(), owner.st_uid, owner.st_gid)
            os.fsync(f.fileno())
        # The final name becomes visible atomically and never replaces a file.
        os.link(temporary, destination)
    finally:
        os.unlink(temporary)
    return destination


def main():
    parser = argparse.ArgumentParser(description="在 Linux 游戏主机生成一枚新的最小范围令牌。")
    parser.add_argument("group", choices=GROUPS, help="read 只读，items 仅物品发放，grant 全部五类发放，mod 运营与处置")
    parser.add_argument("--dir", type=Path, help="现有 PalDefender/RESTAPI/Tokens 路径")
    parser.add_argument("--name", help="可选文件名，不含 .json")
    parser.add_argument("--list", action="store_true", help="仅列出权限，不生成凭据")
    args = parser.parse_args()
    perms = GROUPS[args.group]
    if args.list:
        print("\n".join(perms))
        return 0
    if not args.dir:
        parser.error("创建时需要 --dir")
    if os.name != "posix":
        parser.error("请在 Linux 游戏主机执行，或参照 docs/paldefender.md 手动配置")
    try:
        dest = create(args.dir, args.name or NAMES[args.group], perms)
    except FileExistsError:
        print("同名文件已存在，未覆盖。请使用现有令牌或指定新的 --name。", file=sys.stderr)
        return 1
    except (ValueError, OSError) as exc:
        print(str(exc), file=sys.stderr)
        return 1
    print(f"已创建 {dest}，权限数 {len(perms)}。请核对游戏进程可读性，再重新加载插件配置。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
