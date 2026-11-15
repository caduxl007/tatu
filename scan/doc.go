// Package scan mede tamanhos de diretórios de forma concorrente, com
// deadline total e resultado parcial explícito (scan_status
// complete/partial/unavailable). Entry.ModTime é a atividade mais
// recente do subtree — base das regras de idade. Skip lists evitam
// dupla contagem de subtrees reivindicados por targets específicos.
package scan
