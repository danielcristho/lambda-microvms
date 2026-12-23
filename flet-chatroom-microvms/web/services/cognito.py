"""Sign up and sign in with the Cognito API, called from the browser with fetch."""

import json

from pyodide.http import pyfetch

import config


class AuthError(Exception):
    pass


async def call(action, body):
    res = await pyfetch(
        f"https://cognito-idp.{config.REGION}.amazonaws.com/",
        method="POST",
        headers={"Content-Type": "application/x-amz-json-1.1",
                 "X-Amz-Target": f"AWSCognitoIdentityProviderService.{action}"},
        body=json.dumps({"ClientId": config.CLIENT_ID, **body}),
    )
    data = await res.json()
    if not res.ok:
        raise AuthError(data.get("message", data.get("__type", "sign in failed")))
    return data


async def sign_up(username, password):
    # The pre sign-up trigger confirms the user, no email code needed.
    await call("SignUp", {"Username": username, "Password": password})


async def sign_in(username, password):
    """Returns the ID token."""
    data = await call("InitiateAuth", {"AuthFlow": "USER_PASSWORD_AUTH",
                                       "AuthParameters": {"USERNAME": username, "PASSWORD": password}})
    return data["AuthenticationResult"]["IdToken"]
