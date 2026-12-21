import { Navigate, Route, Routes } from 'react-router-dom';
import { useAuth } from './auth';
import { Layout } from './components/Layout';
import { Spinner } from './components/ui';
import LoginPage from './pages/Login';
import Dashboard from './pages/Dashboard';
import Clusters from './pages/Clusters';
import Nodes from './pages/Nodes';
import Workloads from './pages/Workloads';
import WorkloadDetail from './pages/WorkloadDetail';
import Allocations from './pages/Allocations';
import Scheduling from './pages/Scheduling';
import Intelligence from './pages/Intelligence';
import Recommendations from './pages/Recommendations';
import Automation from './pages/Automation';
import Events from './pages/Events';
import Logs from './pages/Logs';
import Access from './pages/Access';
import Secrets from './pages/Secrets';
import Runtime from './pages/Runtime';
import System from './pages/System';

export default function App() {
  const { user, ready } = useAuth();
  if (!ready) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spinner label="Restoring session…" />
      </div>
    );
  }
  if (!user) return <LoginPage />;
  return (
    <Layout>
      <Routes>
        <Route path="/" element={<Dashboard />} />
        <Route path="/clusters" element={<Clusters />} />
        <Route path="/nodes" element={<Nodes />} />
        <Route path="/workloads" element={<Workloads />} />
        <Route path="/workloads/:namespace/:name" element={<WorkloadDetail />} />
        <Route path="/allocations" element={<Allocations />} />
        <Route path="/scheduling" element={<Scheduling />} />
        <Route path="/intelligence" element={<Intelligence />} />
        <Route path="/recommendations" element={<Recommendations />} />
        <Route path="/automation" element={<Automation />} />
        <Route path="/events" element={<Events />} />
        <Route path="/logs" element={<Logs />} />
        <Route path="/access" element={<Access />} />
        <Route path="/secrets" element={<Secrets />} />
        <Route path="/runtime" element={<Runtime />} />
        <Route path="/system" element={<System />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Layout>
  );
}
