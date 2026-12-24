"""Tic-tac-toe for one room. The state lives in this process, so it survives a suspend and resume.

The server decides every move, so a client can't play out of turn or overwrite a cell.
"""

# Constants for the winning lines, and the board state.

LINES = [(0, 1, 2), (3, 4, 5), (6, 7, 8), (0, 3, 6), (1, 4, 7), (2, 5, 8), (0, 4, 8), (2, 4, 6)]

board = [""] * 9
players = {}  # mark -> username
turn = "X"
winner = None  # X, O, draw, or None while playing


def state():
    return {"type": "game", "board": board, "players": players, "turn": turn, "winner": winner}


def check():
    for a, b, c in LINES:
        if board[a] and board[a] == board[b] == board[c]:
            return board[a]
    return "draw" if all(board) else None


def act(user, action, cell=None):
    """Applies one action. Returns an error text, or None when the state changed."""
    global turn, winner
    if action == "play":
        if user in players.values():
            return "You are already playing"
        mark = next((m for m in ("X", "O") if m not in players), None)
        if not mark:
            return "Both seats are taken"
        players[mark] = user
    elif action == "move":
        if len(players) < 2 or winner:
            return "No game in progress"
        if players.get(turn) != user:
            return "Not your turn"
        if not isinstance(cell, int) or not 0 <= cell < 9 or board[cell]:
            return "Pick an empty cell"
        board[cell] = turn
        winner = check()
        turn = "O" if turn == "X" else "X"
    elif action == "reset":
        if user not in players.values():
            return "Only players can start a new game"
        board[:] = [""] * 9
        turn, winner = "X", None
    else:
        return "Unknown action"
    return None


if __name__ == "__main__":
    assert act("ana", "play") is None and act("ana", "play") == "You are already playing"
    assert act("ben", "play") is None and act("cy", "play") == "Both seats are taken"
    assert act("ben", "move", 0) == "Not your turn"
    for user, cell in (("ana", 0), ("ben", 3), ("ana", 1), ("ben", 4)):
        assert act(user, "move", cell) is None
    assert act("ana", "move", 3) == "Pick an empty cell"
    assert act("ana", "move", 2) is None and winner == "X"
    assert act("ben", "move", 5) == "No game in progress"
    assert act("cy", "reset") == "Only players can start a new game"
    assert act("ben", "reset") is None and board == [""] * 9 and winner is None
    print("game ok")
