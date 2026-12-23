import flet as ft

from components.chat_message import Message, render
from components.file_message import file_message
from components.upload_dialog import UploadDialog


class ChatView(ft.Column):
    """Message list, input box, and attach button for one group."""

    def __init__(self, user, picker: ft.FilePicker, on_send, on_attach):
        super().__init__(expand=True)
        self.user, self.picker = user, picker
        self.on_send, self.on_attach = on_send, on_attach
        self.messages = ft.ListView(expand=True, spacing=10, auto_scroll=True)
        self.box = ft.TextField(hint_text="Write a message...", expand=True, shift_enter=True, on_submit=self.send)
        self.controls = [
            ft.Container(self.messages, expand=True, padding=10, border_radius=5,
                         border=ft.Border.all(1, ft.Colors.OUTLINE)),
            ft.Row([
                ft.IconButton(ft.Icons.ATTACH_FILE, tooltip="Attach a file (max 10 MB)", on_click=self.attach),
                self.box,
                ft.IconButton(ft.Icons.SEND_ROUNDED, tooltip="Send", on_click=self.send),
            ]),
        ]

    def add(self, message: Message):
        self.messages.controls.append(render(message, self.user))
        self.update()

    def add_file(self, user, name, size, url, at=None):
        self.messages.controls.append(file_message(user, name, size, url, self.user, at))
        self.update()

    async def send(self, e):
        if self.box.value:
            self.on_send(self.box.value)
            self.box.value = ""
            await self.box.focus()
            self.update()

    async def attach(self, e):
        files = await self.picker.pick_files(dialog_title="Attach a file", with_data=True)
        if files:
            self.page.show_dialog(UploadDialog(files[0], on_confirm=self.on_attach))
