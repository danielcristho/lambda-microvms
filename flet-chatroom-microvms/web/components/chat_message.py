from dataclasses import dataclass
from datetime import datetime

import flet as ft

AVATAR_COLORS = [
    ft.Colors.AMBER, ft.Colors.BLUE, ft.Colors.CYAN, ft.Colors.GREEN, ft.Colors.INDIGO,
    ft.Colors.ORANGE, ft.Colors.PINK, ft.Colors.PURPLE, ft.Colors.RED, ft.Colors.TEAL,
]


@dataclass
class Message:
    user: str
    text: str
    kind: str = "chat"  # chat or system
    at: float | None = None  # server time, epoch seconds


def color_for(user):
    return AVATAR_COLORS[sum(map(ord, user)) % len(AVATAR_COLORS)]


def avatar(user):
    return ft.CircleAvatar(content=ft.Text(user[:1].upper()), color=ft.Colors.WHITE, bgcolor=color_for(user), radius=16)


def bubble(user, body: ft.Control, mine: bool, at=None):
    """Own messages on the right, others on the left with avatar and name on top."""
    parts = [] if mine else [ft.Text(user, size=12, weight=ft.FontWeight.BOLD, color=color_for(user))]
    parts += [body, ft.Text((datetime.fromtimestamp(at) if at else datetime.now()).strftime("%H:%M"), size=10, color=ft.Colors.ON_SURFACE_VARIANT,
                            text_align=ft.TextAlign.RIGHT)]
    box = ft.Container(
        ft.Column(parts, tight=True, spacing=2, horizontal_alignment=ft.CrossAxisAlignment.STRETCH),
        padding=ft.Padding.symmetric(horizontal=12, vertical=8),
        max_width=420,
        bgcolor=ft.Colors.GREEN_100 if mine else ft.Colors.SURFACE_CONTAINER_HIGHEST,
        border_radius=ft.BorderRadius.only(
            top_left=12 if mine else 2, top_right=2 if mine else 12, bottom_left=12, bottom_right=12,
        ),
    )
    row = [box] if mine else [avatar(user), box]
    return ft.Row(row, alignment=ft.MainAxisAlignment.END if mine else ft.MainAxisAlignment.START,
                  vertical_alignment=ft.CrossAxisAlignment.START)


def render(message: Message, me: str):
    if message.kind == "system":
        return ft.Row([ft.Text(message.text, italic=True, size=12, color=ft.Colors.ON_SURFACE_VARIANT)],
                      alignment=ft.MainAxisAlignment.CENTER)
    return bubble(message.user, ft.Text(message.text, selectable=True), message.user == me, message.at)
