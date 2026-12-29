// s99app/schema.cue
package main

// #Text reaches menu entries, package metadata, XML and shell scripts, so it holds none of their special characters.
#Text: =~#"^[^"'`\\$%<>&;\r\n]+$"#

// #Path is relative to app.cue and stays inside its directory.
#Path: =~"^[A-Za-z0-9_][A-Za-z0-9_./-]*$" & !~#"\.\."#

#Config: {
	// name is the program's file name and also names its packages, menu entry, icon and user directories.
	name: =~"^[a-z][a-z0-9-]*$" @go(Name)
	// title is the name people read in the menu and the installers.
	title: #Text @go(Title,type=string)
	// product is the full name, which heads each version in CHANGELOG.md and THIRD_PARTY_NOTICES.
	product:     #Text | *title @go(Product,type=string)
	description: #Text          @go(Description,type=string)
	publisher:   #Text          @go(Publisher,type=string)
	copyright:   #Text          @go(Copyright,type=string)
	// license is an SPDX expression.
	license:  #Text                              @go(License,type=string)
	homepage: =~#"^https://[A-Za-z0-9._~/#-]+$"# @go(Homepage)
	// identity is the program's Windows assembly identity, such as com.example.app.
	identity: =~#"^[a-z0-9-]+(\.[a-z0-9-]+)+$"# @go(Identity)
	// section is the Debian archive section.
	section: =~"^[a-z]+$" @go(Section)
	menu:    #Menu        @go(Menu)

	// main is the program's Go package, and window the directory of the built frontend it embeds.
	main:     #Path | *"backend"                 @go(Main,type=string)
	window:   #Path | *"backend/frontend/public" @go(Window,type=string)
	frontend: #Path | *"frontend"                @go(Frontend,type=string)
	// icons is the hicolor directory traygen's appIcon wrote.
	icons: #Path @go(Icons,type=string)
	// version is the Go file that carries VERSION, name and title as the constants version, appID and displayName. The
	// Windows uninstaller clears what Wails and S99Wails store under them, so application.Options.Name has to be
	// displayName and a runtimestore name appID, or appID, "-" and a profile.
	version: #Path & =~#"\.go$"# @go(Version,type=string)
	// build builds bin/<name> and window for production; generate rewrites every generated file.
	build:     [string, ...string] | *["just", "build"]    @go(Build,type=[]string)
	generate:  [string, ...string] | *["just", "generate"] @go(Generate,type=[]string)
	generated: #Generated                                  @go(Generated)

	// ownModules are Go modules by the app's author that carry no license file.
	ownModules:  [...string] @go(OwnModules,type=[]string)
	windowTest?: #WindowTest @go(WindowTest,optional=nillable)
}

// #Menu is the desktop menu entry. Languages are locale names; en is what every other language falls back to.
#Menu: {
	genericName: {en: #Text, [string]: #Text}
	genericName: _ @go(GenericName,type=map[string]string)
	keywords:    {en: [#Text, ...#Text], [string]: [#Text, ...#Text]}
	keywords:    _ @go(Keywords,type=map[string][]string)
	// categories are from the freedesktop menu specification.
	categories: [#Text, ...#Text] @go(Categories,type=[]string)
}

// #Generated names what generate writes. In a tree, Go and TypeScript files without a "DO NOT EDIT" line are handwritten.
#Generated: {
	files: [...#Path] @go(Files,type=[]string)
	trees: [...#Path] @go(Trees,type=[]string)
	// ignored trees are outside Git, so only their repeatability is checked.
	ignored: [...#Path] @go(Ignored,type=[]string)
}

// #WindowTest is what the window tests need to know about the app.
#WindowTest: {
	// stub is the Go package of a server for the app's window. It prints "url URL" once it listens and logs
	// "request method=METHOD path=PATH" for each request.
	stub: #Path @go(Stub,type=string)
	// request is a call the window makes once it is connected, such as "GET /api/info".
	request: =~"^[A-Z]+ /[^ ]*$" @go(Request)
	// writes are files the first start leaves in the user's home.
	writes: [...=~"^[A-Za-z0-9._/-]+$"] @go(Writes,type=[]string)
}
