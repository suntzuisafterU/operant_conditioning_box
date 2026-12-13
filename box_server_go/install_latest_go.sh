# fetch latest Go version string (e.g. go1.25.6)
GO_VERSION=$(curl -s https://go.dev/VERSION?m=text | head -n 1)

# remove any existing Go install
sudo rm -rf /usr/local/go

# download the correct binary for Intel / amd64
curl -LO https://go.dev/dl/${GO_VERSION}.linux-amd64.tar.gz

# install
sudo tar -C /usr/local -xzf ${GO_VERSION}.linux-amd64.tar.gz

# clean up
rm ${GO_VERSION}.linux-amd64.tar.gz

# Do this once:
sudo ln -s /usr/local/go/bin/go /usr/local/bin/go
sudo ln -s /usr/local/go/bin/gofmt /usr/local/bin/gofmt

# verify
which go
go version

