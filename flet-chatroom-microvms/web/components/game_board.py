import flet as ft

MARK_COLORS = {"X": ft.Colors.BLUE_700, "O": ft.Colors.GREEN_700}


class GameBoard(ft.Container):
    """Tic-tac-toe next to the chat. on_action(action, cell=None) sends to the room MicroVM."""

    def __init__(self, on_action):
        super().__init__(width=240, padding=12, border_radius=5, border=ft.Border.all(1, ft.Colors.OUTLINE_VARIANT))
        self.on_action = on_action
        self.status = ft.Text("Press Play to take a seat", size=13, text_align=ft.TextAlign.CENTER)
        self.seats = ft.Text("X: -   O: -", size=12, color=ft.Colors.ON_SURFACE_VARIANT)
        self.cells = [
            ft.Container(width=64, height=64, border_radius=6, alignment=ft.Alignment.CENTER,
                         bgcolor=ft.Colors.SURFACE_CONTAINER_HIGHEST, on_click=lambda e, i=i: self.on_action("move", i))
            for i in range(9)
        ]
        self.play = ft.FilledTonalButton("Play", icon=ft.Icons.SPORTS_ESPORTS, on_click=lambda e: self.on_action("play"))
        self.reset = ft.TextButton("New game", icon=ft.Icons.REFRESH, on_click=lambda e: self.on_action("reset"))
        grid = ft.Column([ft.Row(self.cells[r * 3:r * 3 + 3], spacing=6) for r in range(3)], spacing=6)
        self.content = ft.Column(
            [ft.Text("Tic-tac-toe", weight=ft.FontWeight.BOLD, size=16), self.seats, grid, self.status,
             ft.Row([self.play, self.reset], alignment=ft.MainAxisAlignment.CENTER, wrap=True)],
            horizontal_alignment=ft.CrossAxisAlignment.CENTER, spacing=10,
        )

    def show(self, msg, me):
        """Draws the state the server sent. me is our username."""
        players, turn, winner = msg["players"], msg["turn"], msg["winner"]
        for cell, mark in zip(self.cells, msg["board"]):
            cell.content = ft.Text(mark, size=30, weight=ft.FontWeight.BOLD, color=MARK_COLORS.get(mark)) if mark else None
        self.seats.value = f"X: {players.get('X', '-')}   O: {players.get('O', '-')}"
        if winner == "draw":
            self.status.value = "Draw"
        elif winner:
            self.status.value = f"{players[winner]} wins"
        elif len(players) < 2:
            self.status.value = "Waiting for a second player"
        else:
            self.status.value = "Your turn" if players.get(turn) == me else f"{players[turn]}'s turn"
        self.play.visible = me not in players.values() and len(players) < 2
        self.reset.visible = me in players.values()
        self.update()
