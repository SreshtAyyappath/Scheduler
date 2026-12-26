# Source from the project directory for local development.
if [ -d "$HOME/.nvm/versions/node/v24.22.1/bin" ]; then
  export PATH="$HOME/.nvm/versions/node/v24.22.1/bin:$PATH"
fi
export GOCACHE="$PWD/.local-go"
