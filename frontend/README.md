# SOROFAM front-end

```
npm install
npm run dev          # http://localhost:5173, runs on the in-browser mock
```

Point it at the backend with `VITE_API_URL=http://<linux-host>:8080 npm run dev`,
or proxy through Vite with `VITE_API_URL=same-origin BACKEND=http://<linux-host>:8080 npm run dev`.

In demo mode, Profile → "Preview admin inbox" switches you to the admin view of the chat.

The backend contract, the assumed game rules and the known risks are in [API.md](API.md).
