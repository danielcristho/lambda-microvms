import flet as ft


class AuthForm(ft.Container):
    """Sign in, or create an account. on_submit(username, password, sign_up) is async and raises on failure."""

    def __init__(self, on_submit):
        super().__init__(width=420, padding=30, border_radius=10, bgcolor=ft.Colors.SURFACE_CONTAINER_HIGHEST)
        self.on_submit, self.sign_up = on_submit, False
        self.title = ft.Text(size=28, text_align=ft.TextAlign.CENTER)
        self.user = ft.TextField(label="Username", autofocus=True)
        self.password = ft.TextField(label="Password (min 8 characters)", password=True,
                                     can_reveal_password=True, on_submit=self.submit)
        self.error = ft.Text(color=ft.Colors.ERROR, visible=False)
        self.button = ft.Button(width=150, height=45, on_click=self.submit)
        self.hint = ft.Text()
        self.toggle = ft.TextButton(on_click=self.switch)
        self.content = ft.Column(
            [self.title, self.user, self.password, self.error, self.button,
             ft.Row([self.hint, self.toggle], alignment=ft.MainAxisAlignment.CENTER)],
            horizontal_alignment=ft.CrossAxisAlignment.CENTER,
        )
        self.render()

    def render(self):
        self.title.value = "Create your account" if self.sign_up else "Sign in"
        self.button.content = "Sign up" if self.sign_up else "Sign in"
        self.hint.value = "Already have an account?" if self.sign_up else "No account yet?"
        self.toggle.content = "Sign in" if self.sign_up else "Sign up"

    def switch(self, e):
        self.sign_up = not self.sign_up
        self.error.visible = False
        self.render()
        self.update()

    async def submit(self, e):
        for f in (self.user, self.password):
            f.error = None if f.value else "Required"
        self.error.visible = False
        if not (self.user.value and self.password.value):
            self.update()
            return
        self.button.disabled = True
        self.button.content = "Joining..."
        self.update()
        try:
            await self.on_submit(self.user.value.strip(), self.password.value, self.sign_up)
        except Exception as err:
            self.error.value, self.error.visible = str(err), True
            self.button.disabled = False
            self.render()
            self.update()
