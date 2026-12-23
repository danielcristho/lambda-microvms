package main

import (
	"os"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"

	"flet-chatroom-microvms/stacks/api"
	"flet-chatroom-microvms/stacks/auth"
	"flet-chatroom-microvms/stacks/room"
	"flet-chatroom-microvms/stacks/storage"
	"flet-chatroom-microvms/stacks/web"
)

func main() {
	defer jsii.Close()
	app := awscdk.NewApp(nil)
	env := awscdk.StackProps{Env: &awscdk.Environment{
		Account: jsii.String(os.Getenv("CDK_DEFAULT_ACCOUNT")),
		Region:  jsii.String("us-east-1"),
	}}

	store := storage.New(app, "chat-storage-stack", &env)
	users := auth.New(app, "chat-auth-stack", &env)
	chat := room.New(app, "chat-room-stack", &room.Props{
		StackProps: env, Bucket: store.Bucket,
		UserPoolId: users.Pool.UserPoolId(), ClientId: users.Client.UserPoolClientId(),
	})
	web.New(app, "chat-web-stack", &env)
	api.New(app, "chat-api-stack", &api.Props{StackProps: env, Room: chat.Image, Pool: users.Pool, Client: users.Client})

	app.Synth(nil)
}
