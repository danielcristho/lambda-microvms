"""Flet static app. Sign in with Cognito, then chat in Lobby or private group MicroVMs."""

import flet as ft

from components.auth_form import AuthForm
from components.chat_message import Message
from components.game_board import GameBoard
from services import api, cognito
from views.chat_view import ChatView
from ws_client import ChatSocket


def main(page: ft.Page):
    page.title = "MicroVM Chatroom"
    page.horizontal_alignment = ft.CrossAxisAlignment.CENTER
    page.vertical_alignment = ft.MainAxisAlignment.CENTER
    picker = ft.FilePicker()
    page.services.append(picker)

    def show(*controls):
        page.controls.clear()
        page.add(*controls)

    async def login(username, password, sign_up):
        if sign_up:
            await cognito.sign_up(username, password)
        id_token = await cognito.sign_in(username, password)
        groups = await api.list_groups(id_token)
        room = await api.join_group(id_token, "lobby")
        open_app(username, id_token, groups, room)

    def open_app(username, id_token, initial_groups, initial_room):
        state = {"groups": initial_groups, "room_id": initial_room["room"], "room_name": initial_room.get("name", "Lobby"), "socket": None}
        pending = {}  # file name -> picked file and S3 key, until the upload finishes

        sidebar_list = ft.ListView(expand=True, spacing=4)
        room_title = ft.Text(state["room_name"], size=22, weight=ft.FontWeight.BOLD)
        invite_btn = ft.OutlinedButton("Invite", icon=ft.Icons.PERSON_ADD, visible=False)
        status_text = ft.Text("", size=12, color=ft.Colors.ON_SURFACE_VARIANT)

        def system(text):
            chat.add(Message("", text, "system"))

        def attach(file):
            if state["socket"]:
                pending[file.name] = {"file": file}
                state["socket"].send(type="upload", name=file.name, size=file.size)

        async def received(msg):
            kind = msg.get("type")
            if kind == "joined":
                chat.user = msg["user"]
            elif kind == "system":
                system(msg["text"])
            elif kind == "chat":
                chat.add(Message(msg["user"], msg["text"], at=msg.get("at")))
            elif kind == "file":
                chat.add_file(msg["user"], msg["name"], msg["size"], msg["url"], msg.get("at"))
            elif kind == "game":
                board.show(msg, chat.user)
            elif kind == "error":
                system(msg["text"])
            elif kind == "upload_url" and msg["name"] in pending:
                item = pending[msg["name"]]
                item["key"] = msg["key"]
                system(f"uploading {msg['name']}...")
                await picker.upload([ft.FilePickerUploadFile(upload_url=msg["url"], method="PUT", id=item["file"].id)])

        def uploaded(e: ft.FilePickerUploadEvent):
            item = pending.get(e.file_name)
            if e.error:
                system(f"upload failed: {e.error}")
                pending.pop(e.file_name, None)
            elif item and e.progress == 1 and state["socket"]:
                state["socket"].send(type="file", key=item["key"], name=e.file_name, size=item["file"].size)
                pending.pop(e.file_name, None)

        picker.on_upload = uploaded
        board = GameBoard(on_action=lambda action, cell=None: state["socket"] and state["socket"].send(type="game", action=action, cell=cell))
        chat = ChatView(
            username,
            picker,
            on_send=lambda text: state["socket"] and state["socket"].send(type="chat", text=text),
            on_attach=attach,
        )

        def render_sidebar():
            sidebar_list.controls.clear()
            for g in state["groups"]:
                active = g["id"] == state["room_id"]
                gid, gname = g["id"], g["name"]
                sidebar_list.controls.append(
                    ft.TextButton(
                        content=ft.Text(
                            gname,
                            weight=ft.FontWeight.BOLD if active else ft.FontWeight.NORMAL,
                            max_lines=1,
                            overflow=ft.TextOverflow.ELLIPSIS,
                        ),
                        style=ft.ButtonStyle(
                            bgcolor=ft.Colors.PRIMARY_CONTAINER if active else None,
                            alignment=ft.Alignment.CENTER_LEFT,
                        ),
                        width=190,
                        on_click=lambda e, rid=gid: page.run_task(switch_room, rid),
                    )
                )
            invite_btn.visible = state["room_id"] != "lobby"
            room_title.value = state["room_name"]
            page.update()

        def connect_room(room):
            if state["socket"]:
                state["socket"].close()
            pending.clear()
            chat.messages.controls.clear()
            state["room_id"] = room["room"]
            state["room_name"] = room.get("name", room["room"])
            socket = ChatSocket(
                on_open=lambda: socket.send(type="join", id_token=id_token),
                on_message=lambda msg: page.run_task(received, msg),
                on_close=lambda code: system("sign in again" if code == 4401 else f"disconnected ({code})"),
            )
            state["socket"] = socket
            render_sidebar()
            socket.connect(room["endpoint"], room["token"])

        async def switch_room(group_id):
            status_text.value = "Connecting..."
            page.update()
            try:
                room = await api.join_group(id_token, group_id)
                status_text.value = ""
                connect_room(room)
            except Exception as err:
                status_text.value = str(err)
                page.update()

        async def refresh_groups(e=None):
            try:
                state["groups"] = await api.list_groups(id_token)
                status_text.value = ""
                render_sidebar()
            except Exception as err:
                status_text.value = str(err)
                page.update()

        def open_new_group(e):
            name_field = ft.TextField(label="Group name", autofocus=True)
            err_text = ft.Text("", color=ft.Colors.ERROR, size=12)

            async def submit(_):
                name = (name_field.value or "").strip()
                if not name:
                    err_text.value = "Enter a group name"
                    page.update()
                    return
                try:
                    created = await api.create_group(id_token, name)
                    page.pop_dialog()
                    await refresh_groups()
                    await switch_room(created["id"])
                except Exception as err:
                    err_text.value = str(err)
                    page.update()

            page.show_dialog(ft.AlertDialog(
                title=ft.Text("New group"),
                content=ft.Column([name_field, err_text], tight=True, width=280),
                actions=[
                    ft.TextButton("Cancel", on_click=lambda _: page.pop_dialog()),
                    ft.FilledButton("Create", on_click=submit),
                ],
            ))

        def open_invite(e):
            user_field = ft.TextField(label="Username to invite", autofocus=True)
            err_text = ft.Text("", color=ft.Colors.ERROR, size=12)

            async def submit(_):
                target = (user_field.value or "").strip()
                if not target:
                    err_text.value = "Enter a username"
                    page.update()
                    return
                try:
                    await api.invite_user(id_token, state["room_id"], target)
                    page.pop_dialog()
                    system(f"invited {target} to {state['room_name']}")
                except Exception as err:
                    err_text.value = str(err)
                    page.update()

            page.show_dialog(ft.AlertDialog(
                title=ft.Text(f"Invite to {state['room_name']}"),
                content=ft.Column([user_field, err_text], tight=True, width=280),
                actions=[
                    ft.TextButton("Cancel", on_click=lambda _: page.pop_dialog()),
                    ft.FilledButton("Invite", on_click=submit),
                ],
            ))

        invite_btn.on_click = open_invite

        sidebar = ft.Container(
            width=210,
            padding=10,
            border=ft.Border.all(1, ft.Colors.OUTLINE_VARIANT),
            border_radius=5,
            content=ft.Column([
                ft.Row([
                    ft.Text("Rooms", weight=ft.FontWeight.BOLD, size=16),
                    ft.IconButton(ft.Icons.REFRESH, tooltip="Refresh rooms", on_click=refresh_groups),
                ], alignment=ft.MainAxisAlignment.SPACE_BETWEEN),
                sidebar_list,
                ft.FilledTonalButton("New group", icon=ft.Icons.ADD, on_click=open_new_group, width=190),
            ], expand=True),
        )

        main_col = ft.Column([
            ft.Row([
                room_title,
                ft.Row([status_text, invite_btn], spacing=10),
            ], alignment=ft.MainAxisAlignment.SPACE_BETWEEN),
            ft.Row([chat, board], expand=True, vertical_alignment=ft.CrossAxisAlignment.START),
        ], expand=True)

        page.vertical_alignment = ft.MainAxisAlignment.START
        page.horizontal_alignment = ft.CrossAxisAlignment.STRETCH
        show(ft.Row([sidebar, main_col], expand=True, spacing=12))
        connect_room(initial_room)

    show(AuthForm(on_submit=login))


ft.run(main)
