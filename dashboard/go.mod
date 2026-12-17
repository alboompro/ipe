// Separates the Vite app from the Ipê module so `go test ./...`
// does not walk dashboard/node_modules.
module ipe/dashboard

go 1.25.3
