import { BrowserRouter as Router, Routes, Route, Link, Navigate } from 'react-router-dom';
import type { ReactNode } from 'react';
import { AppStateProvider, useAppState } from './context/AppState';
import { Login } from './pages/Login';
import { Plans } from './pages/Plans';
import { DevInvoice } from './pages/DevInvoice';
import { Checkout } from './pages/Checkout';
import { WebhookSimulator } from './pages/WebhookSimulator';
import { AuthCallback } from './pages/AuthCallback';

const MainNav = () => {
  const { accountId, accessToken, logout } = useAppState();

  return (
    <nav className="navbar">
      <div className="nav-brand">SaaS Billing</div>
      <div className="nav-links">
        {accessToken && accountId ? (
          <>
            <Link to="/plans">Plans</Link>
            <Link to="/webhook-simulator">Webhooks</Link>
            <a href="#" onClick={(e) => { e.preventDefault(); logout(); }}>Logout</a>
          </>
        ) : accessToken ? (
          <>
            <Link to="/">Select account</Link>
            <a href="#" onClick={(e) => { e.preventDefault(); logout(); }}>Logout</a>
          </>
        ) : (
          <Link to="/">Login</Link>
        )}
      </div>
    </nav>
  );
};

const ProtectedRoute = ({ children }: { children: ReactNode }) => {
  const { accessToken } = useAppState();
  return accessToken ? children : <Navigate to="/" replace />;
};

function App() {
  return (
    <AppStateProvider>
      <Router>
        <div className="layout">
          <MainNav />
          
          <main className="main-content">
            <Routes>
              <Route path="/" element={<Login />} />
              <Route path="/auth/callback" element={<AuthCallback />} />
              <Route path="/plans" element={<ProtectedRoute><Plans /></ProtectedRoute>} />
              <Route path="/invoice" element={<ProtectedRoute><DevInvoice /></ProtectedRoute>} />
              <Route path="/checkout" element={<ProtectedRoute><Checkout /></ProtectedRoute>} />
              <Route
                path="/webhook-simulator"
                element={<ProtectedRoute><WebhookSimulator /></ProtectedRoute>}
              />
            </Routes>
          </main>
        </div>
      </Router>
    </AppStateProvider>
  );
}

export default App;
