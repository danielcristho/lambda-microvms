import flet as ft

from components.file_message import human_size

MAX_BYTES = 10 * 1024 * 1024
IMAGE_TYPES = (".png", ".jpg", ".jpeg", ".gif", ".webp")


class UploadDialog(ft.AlertDialog):
    """Preview of a picked file, upload only after the user confirms."""

    def __init__(self, file: ft.FilePickerFile, on_confirm):
        super().__init__(modal=True, title=ft.Text("Send this file?"))
        self.file, self.on_confirm = file, on_confirm
        too_big = (file.size or 0) > MAX_BYTES

        if file.bytes and file.name.lower().endswith(IMAGE_TYPES):
            preview = ft.Image(src=file.bytes, width=320, height=220, fit=ft.BoxFit.CONTAIN, border_radius=8)
        else:
            preview = ft.Icon(ft.Icons.INSERT_DRIVE_FILE_OUTLINED, size=64)

        self.content = ft.Column(
            [
                preview,
                ft.Text(file.name, weight=ft.FontWeight.BOLD),
                ft.Text(human_size(file.size or 0), color=ft.Colors.ON_SURFACE_VARIANT),
                ft.Text("File is larger than 10 MB", color=ft.Colors.ERROR, visible=too_big),
            ],
            tight=True,
            horizontal_alignment=ft.CrossAxisAlignment.CENTER,
        )
        self.actions = [
            ft.TextButton("Cancel", on_click=self.close),
            ft.Button("Send", icon=ft.Icons.UPLOAD, disabled=too_big, on_click=self.confirm),
        ]

    def close(self, e):
        self.page.pop_dialog()

    def confirm(self, e):
        self.page.pop_dialog()
        self.on_confirm(self.file)
