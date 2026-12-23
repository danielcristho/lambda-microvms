import flet as ft

from components.chat_message import bubble


def human_size(n):
    for unit in ("B", "KB", "MB"):
        if n < 1024:
            return f"{n:.0f} {unit}"
        n /= 1024
    return f"{n:.1f} GB"


def file_message(user, name, size, url, me, at=None):
    """Attachment from a group member, with a presigned download link."""
    link = ft.TextButton(f"{name} ({human_size(size or 0)})", icon=ft.Icons.ATTACH_FILE, url=url)
    return bubble(user, link, user == me, at)
